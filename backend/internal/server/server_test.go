package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/acp"
	"github.com/unrealm-ai/kikobot/backend/internal/channels"
	"github.com/unrealm-ai/kikobot/backend/internal/config"
	"github.com/unrealm-ai/kikobot/backend/internal/connectors"
	"github.com/unrealm-ai/kikobot/backend/internal/runtime"
	"github.com/unrealm-ai/kikobot/backend/internal/server"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func setupTestServer(t *testing.T) (*httptest.Server, *config.Config, *store.Store, *runtime.Manager) {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("KIKOBOT_DATA_DIR", dataDir)
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	t.Setenv("KIKOBOT_REPO_ROOT", repoRoot)

	// If managed Node 24 is already installed in user's ~/.kikobot/runtime/node, allow test to find it.
	if os.Getenv("KIKOBOT_NODE_BIN") == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cand := filepath.Join(home, ".kikobot", "runtime", "node", "bin", "node")
			if _, statErr := os.Stat(cand); statErr == nil {
				t.Setenv("KIKOBOT_NODE_BIN", cand)
			}
		}
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config load: %v", err)
	}
	st, err := store.Open(cfg.DBPath(), cfg.DataDir)
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	connSvc := connectors.NewService(st, cfg.ListenAddr)
	acpMgr := acp.NewManager(st, cfg.DataDir, cfg.NodeBin, cfg.ListenAddr, cfg.IdleTimeout)
	rt := runtime.NewManager(cfg, st, connSvc, acpMgr)
	chMgr := channels.NewManager(st)
	chMgr.SetHooks(rt.ExecuteChannelTurn, func(channelID string) {
		rt.Bus().PublishGlobal(runtime.Event{Type: "channels.changed", Payload: map[string]any{"channel_id": channelID}})
	})
	srv := server.New(cfg, st, rt, connSvc, acpMgr, chMgr)
	ts := httptest.NewServer(srv.Handler())
	connSvc.SetListenAddr(ts.URL)
	acpMgr.SetListenAddr(ts.URL)
	t.Cleanup(func() {
		chMgr.Shutdown()
		ts.Close()
		rt.Shutdown()
		acpMgr.Shutdown()
		_ = st.Close()
	})
	return ts, cfg, st, rt
}

func doJSON(t *testing.T, method, url string, body any, out any) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode response from %s %s (status %d): %v", method, url, resp.StatusCode, err)
		}
	}
	return resp
}

// mockOpenAIServer serves deterministic OpenAI Chat Completions (both non-stream for /models/test and SSE streaming for Pi).
func startMockOpenAIServer(t *testing.T) *httptest.Server {
	t.Helper()
	var callNum atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		stream, _ := payload["stream"].(bool)

		// Non-streaming probe from /api/models/test
		if !stream {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "chatcmpl-test",
				"object":  "chat.completion",
				"created": time.Now().Unix(),
				"model":   "mock-gpt",
				"choices": []map[string]any{
					{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": "OK",
						},
						"finish_reason": "stop",
					},
				},
			})
			return
		}

		// Streaming SSE response for Pi 1.5.2!
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, _ := w.(http.Flusher)

		// Inspect if the user asked to write a file or call a GitHub connector MCP tool.
		rawPayload, _ := json.Marshal(payload)
		rawStr := string(rawPayload)
		wantsWrite := strings.Contains(rawStr, "WRITE_DEMO_FILE")
		wantsGitHub := strings.Contains(rawStr, "CALL_GITHUB_CONNECTOR")
		wantsACP := strings.Contains(rawStr, "DISPATCH_ACP_WORKER")
		hasToolResult := strings.Contains(rawStr, `"role":"tool"`)

		n := callNum.Add(1)
		if wantsACP && !hasToolResult {
			acpToolName := ""
			if tools, ok := payload["tools"].([]any); ok {
				for _, tItem := range tools {
					tm, _ := tItem.(map[string]any)
					fn, _ := tm["function"].(map[string]any)
					name, _ := fn["name"].(string)
					if strings.HasSuffix(name, "__dispatch_to_agent") {
						acpToolName = name
						break
					}
				}
			}
			if acpToolName != "" {
				chunks := []map[string]any{
					{
						"id":      fmt.Sprintf("chatcmpl-%d", n),
						"object":  "chat.completion.chunk",
						"created": time.Now().Unix(),
						"model":   "mock-gpt",
						"choices": []map[string]any{{
							"index": 0,
							"delta": map[string]any{
								"role": "assistant",
								"tool_calls": []map[string]any{{
									"index": 0,
									"id":    "call_acp_dispatch",
									"type":  "function",
									"function": map[string]any{
										"name":      acpToolName,
										"arguments": `{"agent_id":"codex","task":"Refactor auth module"}`,
									},
								}},
							},
						}},
					},
					{
						"id":      fmt.Sprintf("chatcmpl-%d", n),
						"object":  "chat.completion.chunk",
						"created": time.Now().Unix(),
						"model":   "mock-gpt",
						"choices": []map[string]any{{
							"index":         0,
							"delta":         map[string]any{},
							"finish_reason": "tool_calls",
						}},
					},
				}
				for _, ch := range chunks {
					b, _ := json.Marshal(ch)
					_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
					if flusher != nil {
						flusher.Flush()
					}
				}
				_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
		}
		if wantsGitHub && !hasToolResult {
			// Find the exposed GitHub MCP tool name declared by Pi!
			ghToolName := ""
			if tools, ok := payload["tools"].([]any); ok {
				for _, tItem := range tools {
					tm, _ := tItem.(map[string]any)
					fn, _ := tm["function"].(map[string]any)
					name, _ := fn["name"].(string)
					if strings.HasSuffix(name, "__github_get_me") {
						ghToolName = name
						break
					}
				}
			}
			if ghToolName != "" {
				chunks := []map[string]any{
					{
						"id":      fmt.Sprintf("chatcmpl-%d", n),
						"object":  "chat.completion.chunk",
						"created": time.Now().Unix(),
						"model":   "mock-gpt",
						"choices": []map[string]any{{
							"index": 0,
							"delta": map[string]any{
								"role": "assistant",
								"tool_calls": []map[string]any{{
									"index": 0,
									"id":    "call_gh_me",
									"type":  "function",
									"function": map[string]any{
										"name":      ghToolName,
										"arguments": `{}`,
									},
								}},
							},
						}},
					},
					{
						"id":      fmt.Sprintf("chatcmpl-%d", n),
						"object":  "chat.completion.chunk",
						"created": time.Now().Unix(),
						"model":   "mock-gpt",
						"choices": []map[string]any{{
							"index":         0,
							"delta":         map[string]any{},
							"finish_reason": "tool_calls",
						}},
					},
				}
				for _, ch := range chunks {
					b, _ := json.Marshal(ch)
					_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
					if flusher != nil {
						flusher.Flush()
					}
				}
				_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
		}
		if wantsWrite && !hasToolResult {
			// Emit a real Pi native write tool call!
			chunks := []map[string]any{
				{
					"id":      fmt.Sprintf("chatcmpl-%d", n),
					"object":  "chat.completion.chunk",
					"created": time.Now().Unix(),
					"model":   "mock-gpt",
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"index": 0,
								"id":    "call_write_demo",
								"type":  "function",
								"function": map[string]any{
									"name":      "write",
									"arguments": `{"path":"hello-from-kiko.txt","content":"KikoBot Pi worked!"}`,
								},
							}},
						},
					}},
				},
				{
					"id":      fmt.Sprintf("chatcmpl-%d", n),
					"object":  "chat.completion.chunk",
					"created": time.Now().Unix(),
					"model":   "mock-gpt",
					"choices": []map[string]any{{
						"index":         0,
						"delta":         map[string]any{},
						"finish_reason": "tool_calls",
					}},
				},
			}
			for _, ch := range chunks {
				b, _ := json.Marshal(ch)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
				if flusher != nil {
					flusher.Flush()
				}
			}
			_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		}

		replyText := "你好！我是 Kiko，已经收到你的消息并完成处理。"
		if hasToolResult {
			replyText = "已经在工作目录中创建了 `hello-from-kiko.txt`。"
		}
		chunks := []map[string]any{
			{
				"id":      fmt.Sprintf("chatcmpl-%d", n),
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   "mock-gpt",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": replyText},
				}},
			},
			{
				"id":      fmt.Sprintf("chatcmpl-%d", n),
				"object":  "chat.completion.chunk",
				"created": time.Now().Unix(),
				"model":   "mock-gpt",
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
			},
		}
		for _, ch := range chunks {
			b, _ := json.Marshal(ch)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			if flusher != nil {
				flusher.Flush()
			}
		}
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPAPIAndRealPiExecution(t *testing.T) {
	ts, cfg, _, _ := setupTestServer(t)
	mockLLM := startMockOpenAIServer(t)

	// 1. Verify default Kiko bot exists via HTTP API.
	var botsResp struct {
		Items []store.Bot `json:"items"`
	}
	resp := doJSON(t, http.MethodGet, ts.URL+"/api/bots", nil, &botsResp)
	if resp.StatusCode != http.StatusOK || len(botsResp.Items) != 1 || botsResp.Items[0].Name != "Kiko" {
		t.Fatalf("unexpected /api/bots response: status=%d items=%+v", resp.StatusCode, botsResp.Items)
	}
	kiko := botsResp.Items[0]

	// 2. Test model probe & create model pointing at local mock OpenAI.
	var probeRes struct {
		OK    bool   `json:"ok"`
		Reply string `json:"reply"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/models/test", map[string]any{
		"protocol": "chat_completions",
		"base_url": mockLLM.URL + "/v1",
		"model_id": "mock-gpt",
		"api_key":  "sk-mock",
	}, &probeRes)
	if !probeRes.OK || probeRes.Reply != "OK" {
		t.Fatalf("expected model probe OK, got %+v", probeRes)
	}

	var createdModel store.ModelProfile
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/models", map[string]any{
		"name":     "Mock GPT",
		"protocol": "chat_completions",
		"base_url": mockLLM.URL + "/v1",
		"model_id": "mock-gpt",
		"api_key":  "sk-mock",
	}, &createdModel)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create model status %d", resp.StatusCode)
	}

	// 3. Create a second Bot & a Group Chat.
	var bot2 store.Bot
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/bots", map[string]any{
		"name": "测试助手",
		"role": "QA Bot",
	}, &bot2)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create bot2 status %d", resp.StatusCode)
	}

	var grp store.Conversation
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/conversations/group", map[string]any{
		"title":          "测试协作群",
		"member_bot_ids": []string{kiko.ID, bot2.ID},
	}, &grp)
	if resp.StatusCode != http.StatusCreated || len(grp.Members) != 2 {
		t.Fatalf("create group failed: status=%d grp=%+v", resp.StatusCode, grp)
	}

	// 4. End-to-end REAL Pi 1.5.2 RPC execution (requires Node >= 22.19 & runtime/node_modules).
	if !cfg.NodeOK || !cfg.PiOK {
		t.Skipf("skipping real Pi RPC execution test: node_ok=%v (%s) pi_ok=%v (%s)", cfg.NodeOK, cfg.NodeNote, cfg.PiOK, cfg.PiNote)
	}

	// Send a message asking Kiko to write a file via Pi native tool!
	var sendRes map[string]any
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/conversations/"+kiko.PrimaryConv+"/messages", map[string]any{
		"text": "请帮我执行 WRITE_DEMO_FILE",
	}, &sendRes)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("send message failed: status=%d", resp.StatusCode)
	}

	// Poll until assistant message finishes.
	deadline := time.Now().Add(30 * time.Second)
	var finalMsg *store.Message
	for time.Now().Before(deadline) {
		var msgResp struct {
			Items []store.Message `json:"items"`
			Busy  bool            `json:"busy"`
		}
		doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+kiko.PrimaryConv+"/messages", nil, &msgResp)
		for i := range msgResp.Items {
			m := msgResp.Items[i]
			if m.Role == "assistant" && m.Status != "streaming" {
				finalMsg = &m
				break
			}
		}
		if finalMsg != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if finalMsg == nil {
		t.Fatalf("timed out waiting for real Pi turn to finish")
	}
	if finalMsg.Status != "completed" {
		t.Fatalf("expected completed assistant message, got status=%s err=%q content=%q", finalMsg.Status, finalMsg.ErrorText, finalMsg.Content)
	}
	if len(finalMsg.ToolCalls) == 0 || finalMsg.ToolCalls[0].ToolName != "write" {
		t.Fatalf("expected real Pi write tool call recorded, got %+v", finalMsg.ToolCalls)
	}

	// Verify file was genuinely created inside Kiko's local workspace by Pi!
	writtenPath := filepath.Join(kiko.WorkDir, "hello-from-kiko.txt")
	content, err := os.ReadFile(writtenPath)
	if err != nil {
		t.Fatalf("expected Pi to create %s: %v", writtenPath, err)
	}
	if string(content) != "KikoBot Pi worked!" {
		t.Fatalf("unexpected file content written by Pi: %q", string(content))
	}

	// Verify workspace files API lists the newly created file.
	var filesResp struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+kiko.PrimaryConv+"/files", nil, &filesResp)
	found := false
	for _, item := range filesResp.Items {
		if item.Name == "hello-from-kiko.txt" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected hello-from-kiko.txt in workspace files API, got %+v", filesResp.Items)
	}

	// 5. Verify Group Chat real Pi multi-bot dispatch (@测试助手).
	doJSON(t, http.MethodPost, ts.URL+"/api/conversations/"+grp.ID+"/messages", map[string]any{
		"text": "@测试助手 打个招呼",
	}, &sendRes)
	deadline = time.Now().Add(30 * time.Second)
	var groupReply *store.Message
	for time.Now().Before(deadline) {
		var msgResp struct {
			Items []store.Message `json:"items"`
		}
		doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+grp.ID+"/messages", nil, &msgResp)
		for i := range msgResp.Items {
			m := msgResp.Items[i]
			if m.Role == "assistant" && m.SenderBotID == bot2.ID && m.Status != "streaming" {
				groupReply = &m
				break
			}
		}
		if groupReply != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if groupReply == nil || groupReply.Status != "completed" {
		t.Fatalf("expected group @测试助手 Pi reply completed, got %+v", groupReply)
	}

	// 6. Verify REAL Pi 1.5.2 calls KikoBot's built-in GitHub Connector MCP bridge!
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"login":        "kikobot-user",
			"name":         "Kiko Tester",
			"public_repos": 7,
		})
	}))
	defer mockGH.Close()

	var ghConn store.Connector
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/connectors", map[string]any{
		"provider": "github",
		"name":     "测试 GitHub",
		"auth_mode": "pat",
		"config":   map[string]string{"api_base": mockGH.URL},
		"secrets":  map[string]string{"token": "ghp_e2e_token"},
		"bot_ids":  []string{kiko.ID},
	}, &ghConn)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create github connector status %d", resp.StatusCode)
	}
	var connTestRes struct {
		OK           bool   `json:"ok"`
		AccountLabel string `json:"account_label"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/connectors/"+ghConn.ID+"/test", nil, &connTestRes)
	if !connTestRes.OK || !strings.Contains(connTestRes.AccountLabel, "kikobot-user") {
		t.Fatalf("expected github connector test OK, got %+v", connTestRes)
	}

	// Create a fresh topic for Kiko and ask Kiko to invoke the GitHub connector MCP tool via real Pi!
	var ghTopic store.Conversation
	doJSON(t, http.MethodPost, ts.URL+"/api/bots/"+kiko.ID+"/topics", map[string]any{"title": "GitHub测试"}, &ghTopic)
	doJSON(t, http.MethodPost, ts.URL+"/api/conversations/"+ghTopic.ID+"/messages", map[string]any{
		"text": "请调用 CALL_GITHUB_CONNECTOR 查看我的账号",
	}, &sendRes)

	deadline = time.Now().Add(30 * time.Second)
	var ghMsg *store.Message
	for time.Now().Before(deadline) {
		var msgResp struct {
			Items []store.Message `json:"items"`
		}
		doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+ghTopic.ID+"/messages", nil, &msgResp)
		for i := range msgResp.Items {
			m := msgResp.Items[i]
			if m.Role == "assistant" && m.Status != "streaming" {
				ghMsg = &m
				break
			}
		}
		if ghMsg != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if ghMsg == nil || ghMsg.Status != "completed" {
		t.Fatalf("expected real Pi GitHub connector turn completed, got %+v", ghMsg)
	}
	if len(ghMsg.ToolCalls) == 0 || ghMsg.ToolCalls[0].ToolName != "github_get_me" || !strings.Contains(ghMsg.ToolCalls[0].ResultText, "kikobot-user") {
		t.Fatalf("expected real Pi to call github_get_me MCP tool and receive kikobot-user, got %+v", ghMsg.ToolCalls)
	}

	// 7. Verify REAL Pi 1.5.2 dispatches work to a local ACP Worker Agent via /mcp/agents/{bot_id}!
	acpScript := filepath.Join(t.TempDir(), "e2e_mock_acp.py")
	pyCode := `import json, sys
for line in sys.stdin:
    line = line.strip()
    if not line: continue
    m = json.loads(line)
    meth, rid = m.get("method", ""), m.get("id")
    if meth == "initialize":
        print(json.dumps({"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":1,"agentInfo":{"name":"mock-codex","version":"0.1"}}}), flush=True)
    elif meth == "session/new":
        print(json.dumps({"jsonrpc":"2.0","id":rid,"result":{"sessionId":"e2e_sess_1"}}), flush=True)
    elif meth == "session/prompt":
        sid = m["params"]["sessionId"]
        txt = m["params"]["prompt"][0]["text"]
        print(json.dumps({"jsonrpc":"2.0","method":"session/update","params":{"sessionId":sid,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ACP_RESULT_OK: " + txt}}}}), flush=True)
        print(json.dumps({"jsonrpc":"2.0","id":rid,"result":{"stopReason":"end_turn"}}), flush=True)
`
	if err := os.WriteFile(acpScript, []byte(pyCode), 0o755); err != nil {
		t.Fatalf("write mock acp: %v", err)
	}
	var createdAgent store.WorkerAgent
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/agents", map[string]any{
		"preset":       "codex",
		"name":         "Mock Codex",
		"description":  "E2E ACP test worker",
		"capabilities": []string{"coding", "refactor"},
		"command":      "python3",
		"args":         []string{"-u", acpScript},
	}, &createdAgent)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create worker agent status %d", resp.StatusCode)
	}
	var agentTestRes struct {
		OK bool `json:"ok"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/api/agents/"+createdAgent.ID+"/test", nil, &agentTestRes)
	if !agentTestRes.OK {
		t.Fatalf("expected worker agent handshake test OK")
	}

	var acpTopic store.Conversation
	doJSON(t, http.MethodPost, ts.URL+"/api/bots/"+kiko.ID+"/topics", map[string]any{"title": "ACP派活测试"}, &acpTopic)
	doJSON(t, http.MethodPost, ts.URL+"/api/conversations/"+acpTopic.ID+"/messages", map[string]any{
		"text": "请调用 DISPATCH_ACP_WORKER 帮我重构认证模块",
	}, &sendRes)

	deadline = time.Now().Add(30 * time.Second)
	var acpMsg *store.Message
	for time.Now().Before(deadline) {
		var msgResp struct {
			Items []store.Message `json:"items"`
		}
		doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+acpTopic.ID+"/messages", nil, &msgResp)
		for i := range msgResp.Items {
			m := msgResp.Items[i]
			if m.Role == "assistant" && m.Status != "streaming" {
				acpMsg = &m
				break
			}
		}
		if acpMsg != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if acpMsg == nil || acpMsg.Status != "completed" {
		t.Fatalf("expected real Pi ACP dispatch turn completed, got %+v", acpMsg)
	}
	if len(acpMsg.ToolCalls) == 0 || acpMsg.ToolCalls[0].ToolName != "dispatch_to_agent" || !strings.Contains(acpMsg.ToolCalls[0].ResultText, "ACP_RESULT_OK") {
		t.Fatalf("expected real Pi to call dispatch_to_agent and get ACP_RESULT_OK, got %+v", acpMsg.ToolCalls)
	}

	var runsResp struct {
		Items []store.AgentRun `json:"items"`
	}
	doJSON(t, http.MethodGet, ts.URL+"/api/conversations/"+acpTopic.ID+"/agent-runs", nil, &runsResp)
	if len(runsResp.Items) != 1 || runsResp.Items[0].Status != "completed" || !strings.Contains(runsResp.Items[0].OutputText, "ACP_RESULT_OK") {
		t.Fatalf("expected 1 completed persisted agent run, got %+v", runsResp.Items)
	}
}

func TestIMChannelHTTPAPI(t *testing.T) {
	ts, _, _, _ := setupTestServer(t)

	// 1. Catalog lists all 4 zero-public-IP IM platforms.
	var catResp struct {
		Items []channels.PlatformMeta `json:"items"`
	}
	resp := doJSON(t, http.MethodGet, ts.URL+"/api/channels/catalog", nil, &catResp)
	if resp.StatusCode != http.StatusOK || len(catResp.Items) != 4 {
		t.Fatalf("expected 4 platforms in catalog, status=%d got=%d", resp.StatusCode, len(catResp.Items))
	}

	// 2. Mock Telegram Bot API so we can test draft + saved test + live CRUD safely.
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"id":         1001,
					"username":   "kiko_http_test_bot",
					"first_name": "Kiko HTTP",
				},
			})
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockTG.Close()

	// 3. Draft test passes against mock Telegram API.
	var testRes channels.TestResult
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/channels/test", map[string]any{
		"platform": "telegram",
		"config":   map[string]string{"api_base": mockTG.URL},
		"secrets":  map[string]string{"bot_token": "123456:test-token"},
	}, &testRes)
	if resp.StatusCode != http.StatusOK || !testRes.OK || !strings.Contains(testRes.BotIdentity, "kiko_http_test_bot") {
		t.Fatalf("expected draft test OK, status=%d res=%+v", resp.StatusCode, testRes)
	}

	// 4. Create channel (disabled first, then toggle enabled=true, verify secret preservation).
	var created store.IMChannel
	enabled := false
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/channels", map[string]any{
		"platform":     "telegram",
		"name":         "测试 Telegram 渠道",
		"bot_id":       "kiko",
		"trigger_mode": "mention_in_group",
		"config":       map[string]string{"api_base": mockTG.URL},
		"secrets":      map[string]string{"bot_token": "123456:test-token"},
		"enabled":      enabled,
	}, &created)
	if resp.StatusCode != http.StatusCreated || created.ID == "" || !created.HasSecrets {
		t.Fatalf("create channel failed: status=%d ch=%+v", resp.StatusCode, created)
	}

	// 5. Partial update (toggle enabled only without re-sending config or secret).
	var updated store.IMChannel
	resp = doJSON(t, http.MethodPut, ts.URL+"/api/channels/"+created.ID, map[string]any{
		"enabled": true,
	}, &updated)
	if resp.StatusCode != http.StatusOK || !updated.Enabled || !updated.HasSecrets {
		t.Fatalf("partial update failed: status=%d ch=%+v", resp.StatusCode, updated)
	}

	// 6. Test saved channel using stored secret.
	var savedTest channels.TestResult
	resp = doJSON(t, http.MethodPost, ts.URL+"/api/channels/"+created.ID+"/test", nil, &savedTest)
	if resp.StatusCode != http.StatusOK || !savedTest.OK {
		t.Fatalf("saved channel test failed: status=%d res=%+v", resp.StatusCode, savedTest)
	}

	// 7. System status reports im_channel_count >= 1.
	var sysStatus map[string]any
	resp = doJSON(t, http.MethodGet, ts.URL+"/api/system/status", nil, &sysStatus)
	if resp.StatusCode != http.StatusOK || int(sysStatus["im_channel_count"].(float64)) != 1 {
		t.Fatalf("expected im_channel_count=1, got %+v", sysStatus)
	}

	// 8. Delete channel cleanly.
	resp = doJSON(t, http.MethodDelete, ts.URL+"/api/channels/"+created.ID, nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete channel status=%d", resp.StatusCode)
	}
}
