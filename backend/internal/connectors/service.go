package connectors

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikobot/backend/internal/pi"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type TestResult struct {
	OK           bool   `json:"ok"`
	LatencyMs    int64  `json:"latency_ms"`
	AccountLabel string `json:"account_label,omitempty"`
	Message      string `json:"message"`
}

type oauthPending struct {
	ConnectorID   string
	Provider      string
	RedirectURI   string
	CodeVerifier  string
	ClientID      string
	ClientSecret  string
	TokenEndpoint string
	IsRemoteDCR   bool
	CreatedAt     time.Time
}

// Service manages connector testing, zero-config DCR+PKCE OAuth, global OAuth Apps,
// GitHub CLI web device login, Pi MCP mapping, and the built-in Streamable HTTP MCP bridge.
type Service struct {
	store         *store.Store
	listenAddr    string
	internalToken string
	httpClient    *http.Client
	oauthMu       sync.Mutex
	oauthStates   map[string]oauthPending
	ghMu          sync.Mutex
	ghLogins      map[string]*ghLoginHandle
}

func NewService(st *store.Store, listenAddr string) *Service {
	var tok [24]byte
	_, _ = rand.Read(tok[:])
	return &Service{
		store:         st,
		listenAddr:    listenAddr,
		internalToken: hex.EncodeToString(tok[:]),
		httpClient:    &http.Client{Timeout: 25 * time.Second},
		oauthStates:   map[string]oauthPending{},
		ghLogins:      map[string]*ghLoginHandle{},
	}
}

func (s *Service) SetListenAddr(addr string) {
	s.listenAddr = addr
}

func (s *Service) InternalToken() string {
	return s.internalToken
}

// Test verifies real upstream connectivity for any built-in, remote MCP, or OAuth MCP connector.
func (s *Service) Test(ctx context.Context, c store.Connector) TestResult {
	start := time.Now()
	meta, ok := FindProvider(c.Provider)
	if !ok {
		return TestResult{OK: false, Message: fmt.Sprintf("未知连接器类型: %s", c.Provider)}
	}

	var (
		accountLabel string
		err          error
	)

	switch {
	case meta.Kind == "remote_oauth_mcp" && c.AuthMode != "api_key":
		tok, tokErr := s.ensureRemoteOAuthToken(ctx, &c)
		if tokErr != nil {
			err = tokErr
		} else {
			err = s.probeMCPWithHeaders(ctx, meta.RemoteEndpoint, map[string]string{
				"Authorization": "Bearer " + tok,
			})
			accountLabel = c.AccountLabel
			if accountLabel == "" {
				accountLabel = meta.Name + " (OAuth 已授权)"
			}
		}
	case meta.Kind == "remote_mcp":
		endpoint, headers := resolveRemoteMCP(c, meta)
		err = s.probeMCPWithHeaders(ctx, endpoint, headers)
		accountLabel = meta.Name
	default:
		switch c.Provider {
		case "gmail":
			accountLabel, err = s.testGmail(ctx, c)
		case "github":
			accountLabel, err = s.testGitHub(ctx, c)
		case "email":
			accountLabel, err = s.testGenericEmail(ctx, c)
		case "notion":
			accountLabel, err = s.testNotion(ctx, c)
		case "slack":
			accountLabel, err = s.testSlack(ctx, c)
		case "tavily":
			accountLabel, err = s.testTavily(ctx, c)
		default:
			err = fmt.Errorf("暂不支持测试连接器 %s", c.Provider)
		}
	}

	latency := time.Since(start).Milliseconds()
	if err != nil {
		if c.ID != "" {
			_ = s.store.RecordConnectorStatus(c.ID, "error", "", err.Error())
		}
		return TestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   err.Error(),
		}
	}
	if c.ID != "" {
		_ = s.store.RecordConnectorStatus(c.ID, "connected", accountLabel, "")
	}
	msg := fmt.Sprintf("连接成功（%d ms）", latency)
	if accountLabel != "" {
		msg = fmt.Sprintf("连接成功（%d ms）· %s", latency, accountLabel)
	}
	return TestResult{
		OK:           true,
		LatencyMs:    latency,
		AccountLabel: accountLabel,
		Message:      msg,
	}
}

func (s *Service) probeMCPWithHeaders(ctx context.Context, endpoint string, headers map[string]string) error {
	if endpoint == "" {
		return errors.New("缺少远程 MCP 地址")
	}
	initReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]string{"name": "kikobot", "version": "0.1.0"},
		},
	}
	rawBody, _ := json.Marshal(initReq)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接远程 MCP 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("远程 MCP 返回 HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	return nil
}

// ---------- OAuth 2.0 Flow (DCR + PKCE for Notion/Linear/Sentry/Atlassian, Global OAuth Apps for Google/GitHub/Slack) ----------

func (s *Service) resolveOAuthAppCredentials(c store.Connector, appProvider string) (clientID, clientSecret string) {
	// Per-connector credentials override if explicitly set; otherwise read global product-level OAuth App.
	clientID = strings.TrimSpace(c.Config["client_id"])
	clientSecret = strings.TrimSpace(c.Secrets["client_secret"])
	if (clientID == "" || clientSecret == "") && appProvider != "" {
		if app, err := s.store.GetOAuthApp(appProvider); err == nil && app.Configured {
			if clientID == "" {
				clientID = app.ClientID
			}
			if clientSecret == "" {
				clientSecret = app.ClientSecret
			}
		}
	}
	return clientID, clientSecret
}

func (s *Service) StartOAuth(ctx context.Context, c store.Connector, origin string) (string, error) {
	meta, ok := FindProvider(c.Provider)
	if !ok {
		return "", fmt.Errorf("未知连接器 %s", c.Provider)
	}
	var stateBytes [16]byte
	_, _ = rand.Read(stateBytes[:])
	state := hex.EncodeToString(stateBytes[:])
	redirectURI := strings.TrimRight(origin, "/") + "/api/connectors/oauth/callback"
	verifier, challenge := generatePKCE()

	var (
		authURL string
		pending = oauthPending{
			ConnectorID:  c.ID,
			Provider:     c.Provider,
			RedirectURI:  redirectURI,
			CodeVerifier: verifier,
			CreatedAt:    time.Now(),
		}
	)

	switch {
	case meta.Kind == "remote_oauth_mcp":
		asMeta, scope, err := s.discoverMCPOAuth(ctx, meta.RemoteEndpoint)
		if err != nil {
			return "", err
		}
		clientID := strings.TrimSpace(c.Config["client_id"])
		clientSecret := strings.TrimSpace(c.Secrets["client_secret"])
		if clientID == "" {
			var regErr error
			clientID, clientSecret, regErr = s.dynamicRegisterClient(ctx, asMeta.RegistrationEndpoint, redirectURI)
			if regErr != nil {
				return "", regErr
			}
		}
		pending.ClientID = clientID
		pending.ClientSecret = clientSecret
		pending.TokenEndpoint = asMeta.TokenEndpoint
		pending.IsRemoteDCR = true

		q := url.Values{}
		q.Set("response_type", "code")
		q.Set("client_id", clientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
		q.Set("state", state)
		if scope != "" && !strings.Contains(scope, "ema_issuer") {
			q.Set("scope", scope)
		}
		sep := "?"
		if strings.Contains(asMeta.AuthorizationEndpoint, "?") {
			sep = "&"
		}
		authURL = asMeta.AuthorizationEndpoint + sep + q.Encode()

	case c.Provider == "gmail":
		clientID, clientSecret := s.resolveOAuthAppCredentials(c, "google")
		if clientID == "" || clientSecret == "" {
			return "", errors.New("请先在右上角「OAuth 应用配置」中填写 Google OAuth Client ID 与 Secret（仅需配置一次）")
		}
		pending.ClientID = clientID
		pending.ClientSecret = clientSecret
		q := url.Values{}
		q.Set("client_id", clientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
		q.Set("scope", "https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/gmail.send")
		q.Set("state", state)
		authURL = "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode()

	case c.Provider == "github":
		clientID, clientSecret := s.resolveOAuthAppCredentials(c, "github")
		if clientID == "" || clientSecret == "" {
			return "", errors.New("未配置全局 GitHub OAuth 应用，请改用「一键浏览器登录」或先配置 GitHub OAuth 应用")
		}
		pending.ClientID = clientID
		pending.ClientSecret = clientSecret
		q := url.Values{}
		q.Set("client_id", clientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", "repo read:user")
		q.Set("state", state)
		authURL = "https://github.com/login/oauth/authorize?" + q.Encode()

	case c.Provider == "slack":
		clientID, clientSecret := s.resolveOAuthAppCredentials(c, "slack")
		if clientID == "" || clientSecret == "" {
			return "", errors.New("请先在右上角「OAuth 应用配置」中填写 Slack OAuth Client ID 与 Secret（仅需配置一次）")
		}
		pending.ClientID = clientID
		pending.ClientSecret = clientSecret
		q := url.Values{}
		q.Set("client_id", clientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", "channels:read,channels:history,chat:write,groups:read,groups:history")
		q.Set("state", state)
		authURL = "https://slack.com/oauth/v2/authorize?" + q.Encode()

	default:
		return "", fmt.Errorf("连接器 %s 不支持 OAuth 登录", c.Provider)
	}

	s.oauthMu.Lock()
	for k, v := range s.oauthStates {
		if time.Since(v.CreatedAt) > 15*time.Minute {
			delete(s.oauthStates, k)
		}
	}
	s.oauthStates[state] = pending
	s.oauthMu.Unlock()
	return authURL, nil
}

func (s *Service) CompleteOAuth(ctx context.Context, state, code string) (store.Connector, error) {
	s.oauthMu.Lock()
	pending, ok := s.oauthStates[state]
	delete(s.oauthStates, state)
	s.oauthMu.Unlock()
	if !ok || time.Since(pending.CreatedAt) > 15*time.Minute {
		return store.Connector{}, errors.New("OAuth state 无效或已过期，请重新点击登录")
	}
	c, err := s.store.GetConnector(pending.ConnectorID)
	if err != nil {
		return store.Connector{}, err
	}

	// Generic RFC 7591 DCR + PKCE Remote OAuth MCP (Notion, Linear, Sentry, Atlassian)
	if pending.IsRemoteDCR {
		form := url.Values{}
		form.Set("grant_type", "authorization_code")
		form.Set("code", code)
		form.Set("redirect_uri", pending.RedirectURI)
		form.Set("client_id", pending.ClientID)
		form.Set("code_verifier", pending.CodeVerifier)
		if pending.ClientSecret != "" {
			form.Set("client_secret", pending.ClientSecret)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, pending.TokenEndpoint, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return store.Connector{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		if resp.StatusCode >= 300 {
			return store.Connector{}, fmt.Errorf("换取 OAuth Token 失败 (HTTP %d): %s", resp.StatusCode, clampBody(string(raw)))
		}
		var tok struct {
			AccessToken   string `json:"access_token"`
			RefreshToken  string `json:"refresh_token"`
			ExpiresIn     int    `json:"expires_in"`
			WorkspaceName string `json:"workspace_name"`
		}
		if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
			return store.Connector{}, errors.New("授权服务器未返回有效的 access_token")
		}
		cfgUpdates := map[string]string{
			"client_id":      pending.ClientID,
			"token_endpoint": pending.TokenEndpoint,
		}
		secUpdates := map[string]string{
			"access_token": tok.AccessToken,
		}
		if tok.RefreshToken != "" {
			secUpdates["refresh_token"] = tok.RefreshToken
		}
		if pending.ClientSecret != "" {
			secUpdates["client_secret"] = pending.ClientSecret
		}
		if tok.ExpiresIn > 0 {
			secUpdates["token_expiry"] = time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second).Format(time.RFC3339)
		}
		label := tok.WorkspaceName
		if label == "" {
			if meta, ok := FindProvider(c.Provider); ok {
				label = meta.Name + " 已授权账号"
			}
		}
		if err := s.store.UpdateConnectorConfigAndSecrets(c.ID, cfgUpdates, secUpdates, label, "connected", ""); err != nil {
			return store.Connector{}, err
		}
		return s.store.GetConnector(c.ID)
	}

	switch c.Provider {
	case "gmail":
		form := url.Values{}
		form.Set("code", code)
		form.Set("client_id", pending.ClientID)
		form.Set("client_secret", pending.ClientSecret)
		form.Set("redirect_uri", pending.RedirectURI)
		form.Set("code_verifier", pending.CodeVerifier)
		form.Set("grant_type", "authorization_code")
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return store.Connector{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		if resp.StatusCode >= 300 {
			return store.Connector{}, fmt.Errorf("Google 换取 Token 失败 (HTTP %d): %s", resp.StatusCode, string(raw))
		}
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int    `json:"expires_in"`
		}
		if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
			return store.Connector{}, errors.New("Google 未返回 access_token")
		}
		exp := time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second).Format(time.RFC3339)
		updates := map[string]string{
			"access_token": tok.AccessToken,
			"token_expiry": exp,
		}
		if tok.RefreshToken != "" {
			updates["refresh_token"] = tok.RefreshToken
		}
		c.Secrets["access_token"] = tok.AccessToken
		c.Secrets["token_expiry"] = exp
		if tok.RefreshToken != "" {
			c.Secrets["refresh_token"] = tok.RefreshToken
		}
		emailAddr, _ := s.testGmail(ctx, c)
		if err := s.store.UpdateConnectorRuntimeSecrets(c.ID, updates, emailAddr, "connected", ""); err != nil {
			return store.Connector{}, err
		}
		return s.store.GetConnector(c.ID)

	case "github":
		form := url.Values{}
		form.Set("client_id", pending.ClientID)
		form.Set("client_secret", pending.ClientSecret)
		form.Set("code", code)
		form.Set("redirect_uri", pending.RedirectURI)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return store.Connector{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		var tok struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
			ErrorDesc   string `json:"error_description"`
		}
		_ = json.Unmarshal(raw, &tok)
		if tok.AccessToken == "" {
			return store.Connector{}, fmt.Errorf("GitHub 授权失败: %s %s", tok.Error, tok.ErrorDesc)
		}
		return s.saveGitHubToken(ctx, c.ID, tok.AccessToken)

	case "slack":
		form := url.Values{}
		form.Set("client_id", pending.ClientID)
		form.Set("client_secret", pending.ClientSecret)
		form.Set("code", code)
		form.Set("redirect_uri", pending.RedirectURI)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/oauth.v2.access", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return store.Connector{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		var tok struct {
			OK          bool   `json:"ok"`
			Error       string `json:"error"`
			AccessToken string `json:"access_token"`
			Team        struct {
				Name string `json:"name"`
			} `json:"team"`
		}
		_ = json.Unmarshal(raw, &tok)
		if !tok.OK || tok.AccessToken == "" {
			return store.Connector{}, fmt.Errorf("Slack 授权失败: %s", tok.Error)
		}
		if err := s.store.UpdateConnectorRuntimeSecrets(c.ID, map[string]string{
			"token":        tok.AccessToken,
			"access_token": tok.AccessToken,
		}, tok.Team.Name, "connected", ""); err != nil {
			return store.Connector{}, err
		}
		return s.store.GetConnector(c.ID)
	}
	return store.Connector{}, fmt.Errorf("不支持 OAuth 的连接器: %s", c.Provider)
}

// ---------- Pi MCP Config Generation & Built-in Streamable HTTP MCP Endpoint ----------

func (s *Service) ToPiMCPConfigs(conns []store.Connector) []pi.MCPServerConfig {
	out := make([]pi.MCPServerConfig, 0, len(conns))
	for _, c := range conns {
		if !c.Enabled {
			continue
		}
		meta, ok := FindProvider(c.Provider)
		if !ok {
			continue
		}
		serverKey := fmt.Sprintf("conn_%s_%s", c.Provider, shortSuffix(c.ID))
		desc := fmt.Sprintf("%s (%s)", c.Name, meta.Name)
		if c.AccountLabel != "" {
			desc += " - " + c.AccountLabel
		}
		if meta.Kind == "remote_mcp" {
			endpoint, headers := resolveRemoteMCP(c, meta)
			if endpoint == "" {
				continue
			}
			out = append(out, pi.MCPServerConfig{
				Name:        serverKey,
				Description: desc,
				Transport:   "http",
				URL:         endpoint,
				Headers:     headers,
				Exposure:    "direct",
				TimeoutSec:  60,
			})
			continue
		}
		// Both built-in connectors and remote OAuth MCP connectors go through KikoBot's local MCP endpoint
		// so OAuth tokens stay safely in SQLite and refresh transparently!
		baseURL := s.localBaseURL()
		out = append(out, pi.MCPServerConfig{
			Name:        serverKey,
			Description: desc,
			Transport:   "http",
			URL:         baseURL + "/mcp/connectors/" + url.PathEscape(c.ID),
			Headers: map[string]string{
				"Authorization": "Bearer " + s.internalToken,
			},
			Exposure:   "direct",
			TimeoutSec: 60,
		})
	}
	return out
}

func (s *Service) localBaseURL() string {
	addr := strings.TrimSpace(s.listenAddr)
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/")
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "0.0.0.0:") {
		addr = "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return "http://" + addr
}

func resolveRemoteMCP(c store.Connector, meta ProviderMeta) (endpoint string, headers map[string]string) {
	endpoint = strings.TrimSpace(meta.RemoteEndpoint)
	headers = map[string]string{}
	apiKey := strings.TrimSpace(c.Secrets["api_key"])
	if c.Provider == "amap" && apiKey != "" {
		endpoint = endpoint + "?key=" + url.QueryEscape(apiKey)
		return endpoint, headers
	}
	if meta.RemoteHeader != "" && apiKey != "" {
		headers[meta.RemoteHeader] = apiKey
	}
	return endpoint, headers
}

// ServeMCP serves Streamable HTTP MCP requests from Pi for one Connector (built-in or OAuth proxy).
func (s *Service) ServeMCP(w http.ResponseWriter, r *http.Request) {
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(auth), []byte(s.internalToken)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	connID := r.PathValue("id")
	c, err := s.store.GetConnector(connID)
	if err != nil {
		http.Error(w, "connector not found", http.StatusNotFound)
		return
	}
	if !c.Enabled {
		http.Error(w, "connector disabled", http.StatusForbidden)
		return
	}

	if meta, ok := FindProvider(c.Provider); ok && meta.Kind == "remote_oauth_mcp" && c.AuthMode != "api_key" {
		s.proxyRemoteOAuthMCP(w, r, c, meta.RemoteEndpoint)
		return
	}

	mcpSrv := sdk.NewServer(&sdk.Implementation{
		Name:    "kikobot-connector-" + c.Provider,
		Version: "0.1.0",
	}, nil)

	switch c.Provider {
	case "gmail":
		s.registerGmailTools(mcpSrv, c)
	case "github":
		s.registerGitHubTools(mcpSrv, c)
	case "email":
		s.registerGenericEmailTools(mcpSrv, c)
	case "notion":
		s.registerNotionTools(mcpSrv, c)
	case "slack":
		s.registerSlackTools(mcpSrv, c)
	case "tavily":
		s.registerTavilyTools(mcpSrv, c)
	default:
		http.Error(w, "unsupported connector", http.StatusBadRequest)
		return
	}

	transport := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return mcpSrv },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	transport.ServeHTTP(w, r)
}

func toolErr(err error) (*sdk.CallToolResult, any, error) {
	return &sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{
			&sdk.TextContent{Text: err.Error()},
		},
	}, nil, nil
}

func shortSuffix(id string) string {
	clean := strings.ReplaceAll(id, "conn_", "")
	if len(clean) > 6 {
		return clean[:6]
	}
	return clean
}
