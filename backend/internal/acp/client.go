package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ClientConfig configures a spawned ACP (Agent Client Protocol) child process.
type ClientConfig struct {
	Command string
	Args    []string
	Env     map[string]string
	WorkDir string
	DataDir string
	NodeBin string
}

// InitializeResult captures protocol version and agent metadata from ACP `initialize`.
type InitializeResult struct {
	ProtocolVersion int            `json:"protocolVersion"`
	AgentInfo       *AgentInfo     `json:"agentInfo,omitempty"`
	Capabilities    map[string]any `json:"agentCapabilities,omitempty"`
	AuthMethods     []any          `json:"authMethods,omitempty"`
}

type AgentInfo struct {
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// PermissionOption represents one choice offered by an ACP agent in `session/request_permission`.
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

// PermissionRequest carries the normalized details of an incoming `session/request_permission` call.
type PermissionRequest struct {
	SessionID string             `json:"session_id"`
	ToolCall  map[string]any     `json:"tool_call,omitempty"`
	Title     string             `json:"title"`
	Kind      string             `json:"kind"`
	Detail    string             `json:"detail"`
	Locations []string           `json:"locations,omitempty"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOutcome is returned to the ACP agent for `session/request_permission`.
type PermissionOutcome struct {
	OptionID  string
	Cancelled bool
}

// StreamUpdate is a parsed `session/update` notification emitted by an ACP agent.
type StreamUpdate struct {
	SessionID   string
	Kind        string // text | thought | tool | plan
	Text        string
	ToolCallID  string
	ToolTitle   string
	ToolStatus  string
	ToolDetail  string
	Raw         map[string]any
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("ACP RPC error (%d): %s", e.Code, e.Message)
}

type rpcResponse struct {
	Result json.RawMessage
	Err    error
}

// Client is a stateful JSON-RPC 2.0 stdio client speaking the Agent Client Protocol (ACP).
type Client struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	writeMu    sync.Mutex
	nextID     atomic.Int64
	workDir    string

	pendingMu sync.Mutex
	pending   map[string]chan rpcResponse

	cbMu         sync.RWMutex
	onUpdate     func(StreamUpdate)
	onPermission func(context.Context, PermissionRequest) PermissionOutcome

	stderrMu  sync.Mutex
	stderrBuf bytes.Buffer

	doneCh chan struct{}
	alive  atomic.Bool
	init   InitializeResult
}

// StartClient spawns an ACP server subprocess and performs the `initialize` handshake.
func StartClient(ctx context.Context, cfg ClientConfig) (*Client, error) {
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, errors.New("ACP 启动命令不能为空")
	}
	workDir := strings.TrimSpace(cfg.WorkDir)
	if workDir == "" {
		workDir, _ = os.UserHomeDir()
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, fmt.Errorf("prepare acp workdir: %w", err)
	}

	env := buildSubprocessEnv(cfg.DataDir, cfg.NodeBin, cfg.Env)
	resolvedCmd, resolvedArgs := resolveManagedAdapterCommand(ctx, cfg.DataDir, cfg.NodeBin, cfg.Command, cfg.Args, env)

	cmd := exec.Command(resolvedCmd, resolvedArgs...)
	cmd.Dir = workDir
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acp stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("acp stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("acp stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("启动 ACP 进程失败 (%s): %w", resolvedCmd, err)
	}

	c := &Client{
		cmd:     cmd,
		stdin:   stdin,
		workDir: workDir,
		pending: map[string]chan rpcResponse{},
		doneCh:  make(chan struct{}),
	}
	c.alive.Store(true)

	go c.drainStderr(stderr)
	go c.readLoop(stdout)

	initCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	initRes, err := c.Initialize(initCtx)
	if err != nil {
		_ = c.Close()
		stderrText := c.StderrTail()
		if stderrText != "" {
			return nil, fmt.Errorf("ACP initialize 握手失败: %w（stderr: %s）", err, stderrText)
		}
		return nil, fmt.Errorf("ACP initialize 握手失败: %w", err)
	}
	c.init = initRes
	return c, nil
}

func (c *Client) Alive() bool {
	return c != nil && c.alive.Load()
}

func (c *Client) InitInfo() InitializeResult {
	return c.init
}

func (c *Client) StderrTail() string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	return strings.TrimSpace(c.stderrBuf.String())
}

func (c *Client) SetHandlers(
	onUpdate func(StreamUpdate),
	onPermission func(context.Context, PermissionRequest) PermissionOutcome,
) {
	c.cbMu.Lock()
	c.onUpdate = onUpdate
	c.onPermission = onPermission
	c.cbMu.Unlock()
}

func (c *Client) Initialize(ctx context.Context) (InitializeResult, error) {
	params := map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  true,
				"writeTextFile": true,
			},
			"terminal": false,
		},
		"clientInfo": map[string]any{
			"name":    "KikoBot",
			"title":   "KikoBot Local Client",
			"version": "2.0.0",
		},
	}
	raw, err := c.call(ctx, "initialize", params)
	if err != nil {
		return InitializeResult{}, err
	}
	var out InitializeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return InitializeResult{}, fmt.Errorf("decode initialize response: %w", err)
	}
	return out, nil
}

func (c *Client) NewSession(ctx context.Context, cwd string) (string, error) {
	if cwd == "" {
		cwd = c.workDir
	}
	raw, err := c.call(ctx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return "", err
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("decode session/new: %w", err)
	}
	if resp.SessionID == "" {
		return "", errors.New("ACP session/new 返回空的 sessionId")
	}
	return resp.SessionID, nil
}

func (c *Client) Prompt(ctx context.Context, sessionID, text string) (string, error) {
	raw, err := c.call(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt": []map[string]any{
			{
				"type": "text",
				"text": text,
			},
		},
	})
	if err != nil {
		return "", err
	}
	var resp struct {
		StopReason string `json:"stopReason"`
	}
	_ = json.Unmarshal(raw, &resp)
	if resp.StopReason == "" {
		resp.StopReason = "end_turn"
	}
	return resp.StopReason, nil
}

func (c *Client) Cancel(sessionID string) error {
	return c.notify("session/cancel", map[string]any{
		"sessionId": sessionID,
	})
}

func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.alive.Store(false)
	c.writeMu.Lock()
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	c.writeMu.Unlock()

	select {
	case <-c.doneCh:
		return nil
	case <-time.After(1500 * time.Millisecond):
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.doneCh:
		case <-time.After(1500 * time.Millisecond):
		}
		return nil
	}
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if !c.Alive() {
		return nil, errors.New("ACP 进程已退出")
	}
	id := c.nextID.Add(1)
	idKey := fmt.Sprintf("%d", id)
	ch := make(chan rpcResponse, 1)

	c.pendingMu.Lock()
	c.pending[idKey] = ch
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, idKey)
		c.pendingMu.Unlock()
	}()

	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	if err := c.writeJSONLine(payload); err != nil {
		return nil, err
	}

	select {
	case resp := <-ch:
		return resp.Result, resp.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.doneCh:
		if tail := c.StderrTail(); tail != "" {
			return nil, fmt.Errorf("ACP 进程意外退出: %s", tail)
		}
		return nil, errors.New("ACP 进程意外退出")
	}
}

func (c *Client) notify(method string, params any) error {
	if !c.Alive() {
		return nil
	}
	return c.writeJSONLine(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *Client) writeJSONLine(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdin == nil {
		return errors.New("acp stdin closed")
	}
	_, err = c.stdin.Write(raw)
	return err
}

func (c *Client) drainStderr(r io.Reader) {
	buf := make([]byte, 2048)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			c.stderrMu.Lock()
			c.stderrBuf.Write(buf[:n])
			if c.stderrBuf.Len() > 4096 {
				b := c.stderrBuf.Bytes()
				trimmed := append([]byte(nil), b[len(b)-4096:]...)
				c.stderrBuf.Reset()
				c.stderrBuf.Write(trimmed)
			}
			c.stderrMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (c *Client) readLoop(r io.Reader) {
	defer func() {
		_ = c.cmd.Wait()
		c.alive.Store(false)
		c.pendingMu.Lock()
		for k, ch := range c.pending {
			select {
			case ch <- rpcResponse{Err: errors.New("ACP 连接已关闭")}:
			default:
			}
			delete(c.pending, k)
		}
		c.pendingMu.Unlock()
		close(c.doneCh)
	}()

	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				c.handleIncomingLine(trimmed)
			}
		}
		if err != nil {
			return
		}
	}
}

func normalizeIDKey(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return trimmed
}

func (c *Client) handleIncomingLine(line []byte) {
	var env rpcEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return
	}
	idKey := normalizeIDKey(env.ID)

	// 1. Response to a client->agent request.
	if env.Method == "" && idKey != "" {
		c.pendingMu.Lock()
		ch := c.pending[idKey]
		c.pendingMu.Unlock()
		if ch != nil {
			var respErr error
			if env.Error != nil {
				respErr = env.Error
			}
			select {
			case ch <- rpcResponse{Result: env.Result, Err: respErr}:
			default:
			}
		}
		return
	}

	// 2. Agent->client notification (no id).
	if env.Method != "" && idKey == "" {
		if env.Method == "session/update" {
			if upd, ok := parseSessionUpdate(env.Params); ok {
				c.cbMu.RLock()
				fn := c.onUpdate
				c.cbMu.RUnlock()
				if fn != nil {
					fn(upd)
				}
			}
		}
		return
	}

	// 3. Agent->client RPC request (has both method and id).
	if env.Method != "" && idKey != "" {
		go c.handleAgentRequest(env)
	}
}

func (c *Client) handleAgentRequest(env rpcEnvelope) {
	replyResult := func(result any) {
		_ = c.writeJSONLine(map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(env.ID),
			"result":  result,
		})
	}
	replyErr := func(code int, msg string) {
		_ = c.writeJSONLine(map[string]any{
			"jsonrpc": "2.0",
			"id":      json.RawMessage(env.ID),
			"error": map[string]any{
				"code":    code,
				"message": msg,
			},
		})
	}

	switch env.Method {
	case "session/request_permission":
		req := parsePermissionRequest(env.Params)
		c.cbMu.RLock()
		handler := c.onPermission
		c.cbMu.RUnlock()

		var outcome PermissionOutcome
		if handler != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			outcome = handler(ctx, req)
			cancel()
		} else if len(req.Options) > 0 {
			outcome = PermissionOutcome{OptionID: pickAllowOption(req.Options)}
		} else {
			outcome = PermissionOutcome{Cancelled: true}
		}

		if outcome.Cancelled || outcome.OptionID == "" {
			replyResult(map[string]any{
				"outcome": map[string]any{
					"outcome": "cancelled",
				},
			})
			return
		}
		replyResult(map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": outcome.OptionID,
			},
		})

	case "fs/read_text_file":
		var params struct {
			Path  string `json:"path"`
			Line  int    `json:"line"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(env.Params, &params); err != nil || strings.TrimSpace(params.Path) == "" {
			replyErr(-32602, "invalid path")
			return
		}
		target := params.Path
		if !filepath.IsAbs(target) {
			target = filepath.Join(c.workDir, target)
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			replyErr(-32000, err.Error())
			return
		}
		content := string(raw)
		if params.Line > 0 || params.Limit > 0 {
			lines := strings.Split(content, "\n")
			start := 0
			if params.Line > 1 {
				start = params.Line - 1
			}
			if start > len(lines) {
				start = len(lines)
			}
			end := len(lines)
			if params.Limit > 0 && start+params.Limit < end {
				end = start + params.Limit
			}
			content = strings.Join(lines[start:end], "\n")
		}
		replyResult(map[string]any{"content": content})

	case "fs/write_text_file":
		var params struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(env.Params, &params); err != nil || strings.TrimSpace(params.Path) == "" {
			replyErr(-32602, "invalid path")
			return
		}
		target := params.Path
		if !filepath.IsAbs(target) {
			target = filepath.Join(c.workDir, target)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			replyErr(-32000, err.Error())
			return
		}
		if err := os.WriteFile(target, []byte(params.Content), 0o644); err != nil {
			replyErr(-32000, err.Error())
			return
		}
		replyResult(map[string]any{})

	default:
		replyErr(-32601, fmt.Sprintf("method not supported by client: %s", env.Method))
	}
}

func parseSessionUpdate(raw json.RawMessage) (StreamUpdate, bool) {
	var params struct {
		SessionID string         `json:"sessionId"`
		Update    map[string]any `json:"update"`
	}
	if err := json.Unmarshal(raw, &params); err != nil || params.Update == nil {
		return StreamUpdate{}, false
	}
	u := params.Update
	kind, _ := u["sessionUpdate"].(string)
	if kind == "" {
		kind, _ = u["type"].(string)
	}
	out := StreamUpdate{
		SessionID: params.SessionID,
		Raw:       u,
	}

	switch kind {
	case "agent_message_chunk", "content", "message_chunk":
		out.Kind = "text"
		out.Text = extractContentText(u)
		return out, out.Text != ""

	case "agent_thought_chunk", "thought", "thought_chunk":
		out.Kind = "thought"
		out.Text = extractContentText(u)
		return out, out.Text != ""

	case "tool_call", "tool_call_update":
		out.Kind = "tool"
		out.ToolCallID, _ = u["toolCallId"].(string)
		out.ToolTitle, _ = u["title"].(string)
		out.ToolStatus, _ = u["status"].(string)
		if out.ToolTitle == "" {
			if k, _ := u["kind"].(string); k != "" {
				out.ToolTitle = k
			} else {
				out.ToolTitle = "工具调用"
			}
		}
		if out.ToolStatus == "" {
			if kind == "tool_call" {
				out.ToolStatus = "running"
			} else {
				out.ToolStatus = "completed"
			}
		}
		out.ToolDetail = extractToolDetail(u)
		return out, true

	case "plan":
		out.Kind = "plan"
		out.ToolTitle = "执行计划"
		out.ToolDetail = formatPlanEntries(u["entries"])
		return out, out.ToolDetail != ""

	default:
		return StreamUpdate{}, false
	}
}

func extractContentText(u map[string]any) string {
	if s, ok := u["chunk"].(string); ok && s != "" {
		return s
	}
	if s, ok := u["text"].(string); ok && s != "" {
		return s
	}
	switch c := u["content"].(type) {
	case string:
		return c
	case map[string]any:
		if t, ok := c["text"].(string); ok {
			return t
		}
	case []any:
		var b strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return ""
}

func extractToolDetail(u map[string]any) string {
	if rawOut, ok := u["rawOutput"]; ok && rawOut != nil {
		if s, ok := rawOut.(string); ok {
			return truncateStr(s, 600)
		}
		if b, err := json.Marshal(rawOut); err == nil {
			return truncateStr(string(b), 600)
		}
	}
	if c := extractContentText(u); c != "" {
		return truncateStr(c, 600)
	}
	if rawIn, ok := u["rawInput"]; ok && rawIn != nil {
		if b, err := json.Marshal(rawIn); err == nil {
			return truncateStr(string(b), 400)
		}
	}
	return ""
}

func formatPlanEntries(raw any) string {
	entries, ok := raw.([]any)
	if !ok || len(entries) == 0 {
		return ""
	}
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		content, _ := m["content"].(string)
		status, _ := m["status"].(string)
		if content == "" {
			continue
		}
		mark := "○"
		if status == "completed" {
			mark = "✓"
		} else if status == "in_progress" {
			mark = "▶"
		}
		lines = append(lines, fmt.Sprintf("%s %s", mark, content))
	}
	return strings.Join(lines, "\n")
}

func parsePermissionRequest(raw json.RawMessage) PermissionRequest {
	var p struct {
		SessionID string             `json:"sessionId"`
		ToolCall  map[string]any     `json:"toolCall"`
		Options   []PermissionOption `json:"options"`
	}
	_ = json.Unmarshal(raw, &p)
	req := PermissionRequest{
		SessionID: p.SessionID,
		ToolCall:  p.ToolCall,
		Options:   p.Options,
	}
	if p.ToolCall != nil {
		req.Title, _ = p.ToolCall["title"].(string)
		req.Kind, _ = p.ToolCall["kind"].(string)
		req.Detail = extractToolDetail(p.ToolCall)
		if locs, ok := p.ToolCall["locations"].([]any); ok {
			for _, l := range locs {
				if m, ok := l.(map[string]any); ok {
					if path, _ := m["path"].(string); path != "" {
						req.Locations = append(req.Locations, path)
					}
				}
			}
		}
	}
	if req.Title == "" {
		req.Title = "Agent 请求执行操作授权"
	}
	return req
}

func pickAllowOption(opts []PermissionOption) string {
	for _, o := range opts {
		if o.Kind == "allow_once" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		if o.Kind == "allow_always" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		if strings.Contains(strings.ToLower(o.Name), "allow") {
			return o.OptionID
		}
	}
	if len(opts) > 0 {
		return opts[0].OptionID
	}
	return ""
}

var adapterInstallMu sync.Mutex

// resolveManagedAdapterCommand intercepts `npx -y @agentclientprotocol/<pkg>` invocations and
// routes them directly to KikoBot's locally managed `<dataDir>/runtime/acp/node_modules/.bin/<bin>`
// binary (installing once via npm if absent), completely avoiding `npx` concurrency.lock deadlocks
// and repeated cold-start latency.
func resolveManagedAdapterCommand(ctx context.Context, dataDir, nodeBin, command string, args []string, env []string) (string, []string) {
	baseCmd := filepath.Base(strings.TrimSpace(command))
	if dataDir != "" && baseCmd == "npx" {
		pkg := ""
		binName := ""
		extraArgs := []string{}
		for _, a := range args {
			if a == "-y" || a == "--yes" {
				continue
			}
			if pkg == "" && strings.HasPrefix(a, "@agentclientprotocol/") {
				pkg = a
				switch {
				case strings.HasPrefix(a, "@agentclientprotocol/codex-acp"):
					binName = "codex-acp"
				case strings.HasPrefix(a, "@agentclientprotocol/claude-agent-acp"):
					binName = "claude-agent-acp"
				}
				continue
			}
			extraArgs = append(extraArgs, a)
		}
		if pkg != "" && binName != "" {
			acpDir := filepath.Join(dataDir, "runtime", "acp")
			localBin := filepath.Join(acpDir, "node_modules", ".bin", binName)
			if info, err := os.Stat(localBin); err == nil && !info.IsDir() {
				return localBin, extraArgs
			}
			// Auto-install into managed runtime/acp once (serialized).
			adapterInstallMu.Lock()
			if info, err := os.Stat(localBin); err != nil || info.IsDir() {
				_ = os.MkdirAll(acpDir, 0o755)
				npmCmd := resolveCommandWithPath("npm", env)
				installCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
				// Prefer npmmirror for fast reliable downloads in CN, falling back to default registry.
				cmd := exec.CommandContext(installCtx, npmCmd, "install", "--prefix", acpDir, "--registry=https://registry.npmmirror.com", "--no-audit", "--no-fund", pkg)
				cmd.Env = env
				if err := cmd.Run(); err != nil {
					fallback := exec.CommandContext(installCtx, npmCmd, "install", "--prefix", acpDir, "--no-audit", "--no-fund", pkg)
					fallback.Env = env
					_ = fallback.Run()
				}
				cancel()
			}
			adapterInstallMu.Unlock()
			if info, err := os.Stat(localBin); err == nil && !info.IsDir() {
				return localBin, extraArgs
			}
		}
	}
	return resolveCommandWithPath(command, env), args
}

func buildSubprocessEnv(dataDir, nodeBin string, overrides map[string]string) []string {
	home, _ := os.UserHomeDir()
	base := os.Environ()
	envMap := make(map[string]string, len(base)+len(overrides)+2)
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			envMap[kv[:idx]] = kv[idx+1:]
		}
	}
	// Ensure portable Node bin, managed ACP bins, ~/.local/bin, /usr/local/bin, /opt/homebrew/bin are in PATH.
	pathParts := []string{}
	if nodeBin != "" {
		pathParts = append(pathParts, filepath.Dir(nodeBin))
	}
	if dataDir != "" {
		pathParts = append(pathParts, filepath.Join(dataDir, "runtime", "acp", "node_modules", ".bin"))
	}
	for _, d := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		pathParts = append(pathParts, d)
	}
	curPath := envMap["PATH"]
	for _, p := range filepath.SplitList(curPath) {
		if p != "" {
			pathParts = append(pathParts, p)
		}
	}
	seen := map[string]bool{}
	deduped := make([]string, 0, len(pathParts))
	for _, p := range pathParts {
		if !seen[p] {
			seen[p] = true
			deduped = append(deduped, p)
		}
	}
	envMap["PATH"] = strings.Join(deduped, string(os.PathListSeparator))

	for k, v := range overrides {
		if strings.TrimSpace(k) != "" {
			envMap[k] = v
		}
	}
	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

func resolveCommandWithPath(command string, env []string) string {
	if strings.Contains(command, string(os.PathSeparator)) {
		return command
	}
	var pathVal string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			pathVal = strings.TrimPrefix(kv, "PATH=")
			break
		}
	}
	for _, dir := range filepath.SplitList(pathVal) {
		cand := filepath.Join(dir, command)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return command
}

func truncateStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
