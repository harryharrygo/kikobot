package connectors

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type GitHubCLIStatus struct {
	Available bool   `json:"available"`
	LoggedIn  bool   `json:"logged_in"`
	Account   string `json:"account,omitempty"`
}

type GitHubWebLoginSession struct {
	ID              string `json:"id"`
	ConnectorID     string `json:"connector_id"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	Status          string `json:"status"` // pending | waiting | completed | failed | cancelled
	AccountLabel    string `json:"account_label,omitempty"`
	Error           string `json:"error,omitempty"`
}

type ghLoginHandle struct {
	mu      sync.Mutex
	session GitHubWebLoginSession
	cancel  context.CancelFunc
	created time.Time
}

var (
	ghCodeRe = regexp.MustCompile(`\b([A-Z0-9]{4}-[A-Z0-9]{4})\b`)
	ghURLRe  = regexp.MustCompile(`https://github\.com/login/device\S*`)
)

// DetectGitHubCLI checks if the official `gh` CLI is installed and already authenticated.
func (s *Service) DetectGitHubCLI(ctx context.Context) GitHubCLIStatus {
	ghPath, err := exec.LookPath("gh")
	if err != nil || ghPath == "" {
		return GitHubCLIStatus{Available: false}
	}
	st := GitHubCLIStatus{Available: true}
	tokCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tokCtx, ghPath, "auth", "token", "-h", "github.com").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return st
	}
	st.LoggedIn = true
	// Best-effort get login account without failing if offline.
	testConn := store.Connector{
		Provider: "github",
		Secrets:  map[string]string{"token": strings.TrimSpace(string(out))},
	}
	if acc, testErr := s.testGitHub(tokCtx, testConn); testErr == nil {
		st.Account = acc
	}
	return st
}

// ImportGitHubCLI imports an existing logged-in `gh` CLI token directly into a GitHub connector.
func (s *Service) ImportGitHubCLI(ctx context.Context, connID string) (store.Connector, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return store.Connector{}, errors.New("未检测到本机 gh CLI")
	}
	out, err := exec.CommandContext(ctx, ghPath, "auth", "token", "-h", "github.com").Output()
	token := strings.TrimSpace(string(out))
	if err != nil || token == "" {
		return store.Connector{}, errors.New("本机 gh 尚未登录，请点击「浏览器一键登录」")
	}
	return s.saveGitHubToken(ctx, connID, token)
}

func (s *Service) saveGitHubToken(ctx context.Context, connID, token string) (store.Connector, error) {
	testConn := store.Connector{
		Provider: "github",
		Secrets:  map[string]string{"token": token},
	}
	account, err := s.testGitHub(ctx, testConn)
	if err != nil {
		return store.Connector{}, fmt.Errorf("校验 GitHub Token 失败: %w", err)
	}
	if err := s.store.UpdateConnectorRuntimeSecrets(connID, map[string]string{
		"access_token": token,
		"token":        token,
	}, account, "connected", ""); err != nil {
		return store.Connector{}, err
	}
	return s.store.GetConnector(connID)
}

// StartGitHubWebLogin starts an official `gh auth login --web` flow and extracts
// the one-time device code so the user can approve directly in their browser without any Client ID/PAT!
func (s *Service) StartGitHubWebLogin(ctx context.Context, connID string, onCompleted func()) (GitHubWebLoginSession, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return GitHubWebLoginSession{}, errors.New("未找到本机 gh CLI，请安装 gh 或在「OAuth 应用配置」中填写 GitHub OAuth 应用")
	}

	// Fast path: if gh is already authenticated, import immediately!
	if out, tokErr := exec.CommandContext(ctx, ghPath, "auth", "token", "-h", "github.com").Output(); tokErr == nil && strings.TrimSpace(string(out)) != "" {
		conn, saveErr := s.saveGitHubToken(ctx, connID, strings.TrimSpace(string(out)))
		if saveErr == nil {
			if onCompleted != nil {
				onCompleted()
			}
			return GitHubWebLoginSession{
				ID:           store.NewID("ghlogin"),
				ConnectorID:  conn.ID,
				Status:       "completed",
				AccountLabel: conn.AccountLabel,
			}, nil
		}
	}

	runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	cmd := exec.CommandContext(runCtx, ghPath, "auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web", "--skip-ssh-key")
	// Disable interactive prompts (`? Authenticate Git with your GitHub credentials?`, `Press Enter...`)
	// and prevent gh from auto-opening a browser before the UI displays the one-time device code.
	cmd.Env = append(cmd.Environ(), "GH_BROWSER=true", "BROWSER=true", "GH_PROMPT_DISABLED=1")
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		cancel()
		_ = pw.Close()
		_ = pr.Close()
		return GitHubWebLoginSession{}, fmt.Errorf("启动 GitHub 网页登录失败: %w", err)
	}

	handle := &ghLoginHandle{
		session: GitHubWebLoginSession{
			ID:              store.NewID("ghlogin"),
			ConnectorID:     connID,
			VerificationURI: "https://github.com/login/device",
			Status:          "pending",
		},
		cancel:  cancel,
		created: time.Now(),
	}

	s.ghMu.Lock()
	for k, h := range s.ghLogins {
		if time.Since(h.created) > 15*time.Minute {
			delete(s.ghLogins, k)
		}
	}
	s.ghLogins[handle.session.ID] = handle
	s.ghMu.Unlock()

	codeReady := make(chan struct{}, 1)
	doneCh := make(chan struct{})
	var outMu sync.Mutex
	var outLines []string

	go func() {
		defer func() { _ = pr.Close() }()
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" {
				outMu.Lock()
				outLines = append(outLines, line)
				if len(outLines) > 12 {
					outLines = outLines[len(outLines)-12:]
				}
				outMu.Unlock()
			}
			changed := false
			handle.mu.Lock()
			if m := ghCodeRe.FindStringSubmatch(line); len(m) == 2 && handle.session.UserCode == "" {
				handle.session.UserCode = m[1]
				handle.session.Status = "waiting"
				changed = true
			}
			if u := ghURLRe.FindString(line); u != "" {
				handle.session.VerificationURI = u
			}
			handle.mu.Unlock()
			if changed {
				select {
				case codeReady <- struct{}{}:
				default:
				}
			}
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		_ = pw.Close()
		defer cancel()
		defer close(doneCh)

		if runCtx.Err() != nil {
			handle.mu.Lock()
			if handle.session.Status != "cancelled" {
				handle.session.Status = "failed"
				handle.session.Error = "登录超时或已取消"
			}
			handle.mu.Unlock()
			return
		}
		if waitErr != nil {
			// Give scanner a brief moment to drain the final error line from the pipe.
			time.Sleep(50 * time.Millisecond)
			outMu.Lock()
			detail := strings.Join(outLines, " | ")
			outMu.Unlock()
			errMsg := "GitHub 登录未完成: " + waitErr.Error()
			if detail != "" {
				errMsg = "GitHub 登录未完成: " + detail
			}
			handle.mu.Lock()
			handle.session.Status = "failed"
			handle.session.Error = errMsg
			handle.mu.Unlock()
			return
		}
		tokCtx, tokCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer tokCancel()
		out, tokErr := exec.CommandContext(tokCtx, ghPath, "auth", "token", "-h", "github.com").Output()
		token := strings.TrimSpace(string(out))
		if tokErr != nil || token == "" {
			handle.mu.Lock()
			handle.session.Status = "failed"
			handle.session.Error = "未能读取登录后的 GitHub Token"
			handle.mu.Unlock()
			return
		}
		conn, saveErr := s.saveGitHubToken(tokCtx, connID, token)
		handle.mu.Lock()
		if saveErr != nil {
			handle.session.Status = "failed"
			handle.session.Error = saveErr.Error()
		} else {
			handle.session.Status = "completed"
			handle.session.AccountLabel = conn.AccountLabel
		}
		handle.mu.Unlock()
		if saveErr == nil && onCompleted != nil {
			onCompleted()
		}
	}()

	// Wait up to 10s for gh to print the 8-char device code or exit early with an error.
	select {
	case <-codeReady:
	case <-doneCh:
	case <-time.After(10 * time.Second):
	case <-ctx.Done():
	}

	handle.mu.Lock()
	snap := handle.session
	handle.mu.Unlock()
	if snap.Status == "failed" {
		return GitHubWebLoginSession{}, errors.New(snap.Error)
	}
	return snap, nil
}

func (s *Service) GetGitHubWebLogin(id string) (GitHubWebLoginSession, bool) {
	s.ghMu.Lock()
	h, ok := s.ghLogins[id]
	s.ghMu.Unlock()
	if !ok {
		return GitHubWebLoginSession{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.session, true
}

func (s *Service) CancelGitHubWebLogin(id string) {
	s.ghMu.Lock()
	h, ok := s.ghLogins[id]
	s.ghMu.Unlock()
	if !ok {
		return
	}
	h.mu.Lock()
	h.session.Status = "cancelled"
	cancel := h.cancel
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
