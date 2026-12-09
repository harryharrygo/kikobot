package acp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/acp"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

const mockACPPythonScript = `
import json, sys, time

session_counter = 0

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    method = msg.get("method", "")
    req_id = msg.get("id")
    params = msg.get("params") or {}

    if method == "initialize":
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "protocolVersion": 1,
                "agentInfo": {"name": "mock-acp", "title": "Mock ACP Worker", "version": "1.0.0"},
                "agentCapabilities": {"loadSession": True}
            }
        })
    elif method == "session/new":
        session_counter += 1
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {"sessionId": f"sess_{session_counter}"}
        })
    elif method == "session/prompt":
        sid = params.get("sessionId", "sess_1")
        prompt_blocks = params.get("prompt") or []
        text = prompt_blocks[0].get("text", "") if prompt_blocks else ""

        # Emit thinking chunk
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": sid,
                "update": {
                    "sessionUpdate": "agent_thought_chunk",
                    "content": {"type": "text", "text": "Analyzing task..."}
                }
            }
        })
        # Emit tool call start & update
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": sid,
                "update": {
                    "sessionUpdate": "tool_call",
                    "toolCallId": "tc_1",
                    "title": "Run unit tests",
                    "kind": "execute",
                    "status": "running"
                }
            }
        })

        # Optional permission request when task contains NEED_PERM
        if "NEED_PERM" in text:
            send({
                "jsonrpc": "2.0",
                "id": "perm_call_1",
                "method": "session/request_permission",
                "params": {
                    "sessionId": sid,
                    "toolCall": {
                        "toolCallId": "tc_perm",
                        "title": "Write /etc/outside.conf",
                        "kind": "edit",
                        "locations": [{"path": "/etc/outside.conf"}]
                    },
                    "options": [
                        {"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
                        {"optionId": "reject_once", "name": "Reject", "kind": "reject_once"}
                    ]
                }
            })
            # Wait for client's permission response
            perm_line = sys.stdin.readline()
            perm_resp = json.loads(perm_line)
            outcome = (perm_resp.get("result") or {}).get("outcome") or {}
            chosen = outcome.get("optionId") or outcome.get("outcome")
            send({
                "jsonrpc": "2.0",
                "method": "session/update",
                "params": {
                    "sessionId": sid,
                    "update": {
                        "sessionUpdate": "agent_message_chunk",
                        "content": {"type": "text", "text": f"Permission={chosen}; "}
                    }
                }
            })

        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": sid,
                "update": {
                    "sessionUpdate": "tool_call_update",
                    "toolCallId": "tc_1",
                    "title": "Run unit tests",
                    "status": "completed",
                    "rawOutput": "PASS"
                }
            }
        })
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": sid,
                "update": {
                    "sessionUpdate": "agent_message_chunk",
                    "content": {"type": "text", "text": f"Done[{sid}]: {text}"}
                }
            }
        })
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {"stopReason": "end_turn"}
        })
`

func writeMockACPScript(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mock_acp.py")
	if err := os.WriteFile(p, []byte(mockACPPythonScript), 0o755); err != nil {
		t.Fatalf("write mock acp script: %v", err)
	}
	return p
}

func TestACPHandshakeDispatchReuseAndPermissionGate(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	script := writeMockACPScript(t)
	mgr := acp.NewManager(st, dir, "", "127.0.0.1:0", 2*time.Minute)
	defer mgr.Shutdown()

	ag, err := st.CreateWorkerAgent(store.WorkerAgentInput{
		Preset:         "custom",
		Name:           "Mock ACP",
		Description:    "Mock ACP agent for tests",
		Capabilities:   []string{"coding", "testing"},
		Command:        "python3",
		Args:           []string{"-u", script},
		PermissionMode: "auto_workspace",
	})
	if err != nil {
		t.Fatalf("create worker agent: %v", err)
	}

	// 1. Handshake test.
	tr := mgr.TestAgent(context.Background(), ag)
	if !tr.OK || tr.ProtocolVersion != 1 || tr.AgentName != "Mock ACP Worker" {
		t.Fatalf("expected successful ACP handshake, got %+v", tr)
	}

	// 2. Dispatch + SSE streaming + session reuse.
	kiko, _ := st.GetBot(store.DefaultKikoBotID)
	var (
		evMu        sync.Mutex
		eventTypes  []string
		permSeenCh  = make(chan [2]string, 1)
	)
	mgr.SetHooks(func(convID, botID, eventType string, payload any) {
		evMu.Lock()
		eventTypes = append(eventTypes, eventType)
		evMu.Unlock()
		if eventType == "agent.run.permission" {
			if m, ok := payload.(map[string]any); ok {
				runID, _ := m["run_id"].(string)
				reqID, _ := m["request_id"].(string)
				select {
				case permSeenCh <- [2]string{runID, reqID}:
				default:
				}
			}
		}
	}, nil, nil)

	res1, err := mgr.Dispatch(context.Background(), acp.DispatchRequest{
		ConversationID: kiko.PrimaryConv,
		BotID:          kiko.ID,
		AgentID:        ag.ID,
		Task:           "build feature A",
		WorkDir:        kiko.WorkDir,
		ReuseSession:   true,
	})
	if err != nil {
		t.Fatalf("dispatch 1 failed: %v", err)
	}
	if res1.Status != "completed" || !strings.Contains(res1.Output, "Done[sess_1]: build feature A") {
		t.Fatalf("unexpected dispatch 1 result: %+v", res1)
	}

	// Second dispatch with reuse_session=true should reuse sess_1!
	res2, err := mgr.Dispatch(context.Background(), acp.DispatchRequest{
		ConversationID: kiko.PrimaryConv,
		BotID:          kiko.ID,
		AgentID:        ag.ID,
		Task:           "follow up B",
		WorkDir:        kiko.WorkDir,
		ReuseSession:   true,
	})
	if err != nil {
		t.Fatalf("dispatch 2 failed: %v", err)
	}
	if !strings.Contains(res2.Output, "Done[sess_1]: follow up B") {
		t.Fatalf("expected reused sess_1, got: %+v", res2)
	}

	// 3. Out-of-workspace edit under auto_workspace should trigger interactive permission gate!
	go func() {
		pair := <-permSeenCh
		_ = mgr.ResolvePermission(pair[0], pair[1], "allow_once", false)
	}()

	res3, err := mgr.Dispatch(context.Background(), acp.DispatchRequest{
		ConversationID: kiko.PrimaryConv,
		BotID:          kiko.ID,
		AgentID:        ag.ID,
		Task:           "NEED_PERM edit system file",
		WorkDir:        kiko.WorkDir,
		ReuseSession:   true,
	})
	if err != nil {
		t.Fatalf("dispatch 3 (permission) failed: %v", err)
	}
	if !strings.Contains(res3.Output, "Permission=allow_once") {
		t.Fatalf("expected interactive permission allow_once, got %+v", res3)
	}

	// Verify persisted runs in SQLite.
	runs, err := st.ListAgentRunsByConversation(kiko.PrimaryConv, 20)
	if err != nil || len(runs) != 3 {
		t.Fatalf("expected 3 persisted runs, got %d (err=%v)", len(runs), err)
	}
	if len(runs[0].Events) == 0 || runs[0].ThinkingText == "" {
		t.Fatalf("expected tool events and thinking persisted, got %+v", runs[0])
	}

	// Verify DetectLocal returns 4 presets without panicking.
	detected := acp.DetectLocal(dir, "")
	if len(detected) != 4 {
		t.Fatalf("expected 4 detected presets, got %d", len(detected))
	}
}
