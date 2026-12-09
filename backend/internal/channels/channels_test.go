package channels_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikobot/backend/internal/channels"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func openChannelStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestTelegramChannelEndToEndAndDedupe(t *testing.T) {
	st := openChannelStore(t)

	var (
		mu        sync.Mutex
		sentTexts []string
		polled    int
	)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": map[string]any{"username": "kiko_local_bot", "first_name": "KikoTG"},
			})
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			mu.Lock()
			polled++
			n := polled
			mu.Unlock()
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true,
					"result": []map[string]any{
						{
							"update_id": 100,
							"message": map[string]any{
								"message_id": 7,
								"text":       "@kiko_local_bot 帮我看下进度",
								"from":       map[string]any{"id": 42, "first_name": "Alice"},
								"chat":       map[string]any{"id": -999, "type": "group", "title": "项目群"},
							},
						},
					},
				})
				return
			}
			time.Sleep(150 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			sentTexts = append(sentTexts, body.Text)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": 8}})
		}
	}))
	defer mockTG.Close()

	mgr := channels.NewManager(st)
	defer mgr.Shutdown()

	var dispatchedText string
	mgr.SetHooks(func(ctx context.Context, convID, botID, text string) (string, error) {
		mu.Lock()
		dispatchedText = text
		mu.Unlock()
		return "Kiko 已收到：" + text, nil
	}, nil)

	ch, err := st.CreateIMChannel(store.IMChannelInput{
		Platform:    "telegram",
		Name:        "测试 Telegram",
		BotID:       store.DefaultKikoBotID,
		TriggerMode: "mention_in_group",
		Config:      map[string]string{"api_base": mockTG.URL},
		Secrets:     map[string]string{"bot_token": "123:test"},
	})
	if err != nil {
		t.Fatalf("create telegram channel: %v", err)
	}

	tr := mgr.Test(context.Background(), ch)
	if !tr.OK || tr.BotIdentity != "@kiko_local_bot" {
		t.Fatalf("expected telegram test OK, got %+v", tr)
	}

	mgr.SyncChannel(ch.ID)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sentTexts)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sentTexts) != 1 || !strings.Contains(sentTexts[0], "帮我看下进度") || !strings.Contains(dispatchedText, "Alice") {
		t.Fatalf("expected 1 delivered reply, got sent=%+v dispatched=%q", sentTexts, dispatchedText)
	}
}

func TestWeComWebSocketHandshakeAndReply(t *testing.T) {
	st := openChannelStore(t)

	upgrader := websocket.Upgrader{}
	replyCh := make(chan string, 1)
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		var sub map[string]any
		if err := conn.ReadJSON(&sub); err != nil {
			return
		}
		headers, _ := sub["headers"].(map[string]any)
		reqID, _ := headers["req_id"].(string)
		_ = conn.WriteJSON(map[string]any{
			"headers": map[string]string{"req_id": reqID},
			"errcode": 0,
		})

		// Push an inbound WeCom AI Bot message frame.
		_ = conn.WriteJSON(map[string]any{
			"cmd":     "aibot_msg_callback",
			"headers": map[string]string{"req_id": "cb_req_1"},
			"body": map[string]any{
				"msgid":    "wm_msg_1",
				"aibotid":  "aib_demo",
				"chattype": "single",
				"msgtype":  "text",
				"from":     map[string]string{"userid": "zhangsan"},
				"text":     map[string]string{"content": "帮我总结今日待办"},
			},
		})

		// Expect aibot_respond_msg back.
		for {
			var resp struct {
				Cmd  string `json:"cmd"`
				Body struct {
					Stream struct {
						Content string `json:"content"`
					} `json:"stream"`
				} `json:"body"`
			}
			if err := conn.ReadJSON(&resp); err != nil {
				return
			}
			if resp.Cmd == "aibot_respond_msg" {
				select {
				case replyCh <- resp.Body.Stream.Content:
				default:
				}
				return
			}
		}
	}))
	defer wsSrv.Close()
	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")

	mgr := channels.NewManager(st)
	defer mgr.Shutdown()
	mgr.SetHooks(func(ctx context.Context, convID, botID, text string) (string, error) {
		return "今日待办已整理：" + text, nil
	}, nil)

	ch, err := st.CreateIMChannel(store.IMChannelInput{
		Platform: "wecom",
		Name:     "企微测试",
		BotID:    store.DefaultKikoBotID,
		Config:   map[string]string{"bot_id": "aib_demo", "ws_url": wsURL},
		Secrets:  map[string]string{"secret": "wecom_sec"},
	})
	if err != nil {
		t.Fatalf("create wecom channel: %v", err)
	}

	if tr := mgr.Test(context.Background(), ch); !tr.OK {
		t.Fatalf("expected wecom test OK, got %+v", tr)
	}

	mgr.SyncChannel(ch.ID)
	select {
	case got := <-replyCh:
		if !strings.Contains(got, "帮我总结今日待办") {
			t.Fatalf("unexpected wecom reply: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for wecom reply")
	}
}
