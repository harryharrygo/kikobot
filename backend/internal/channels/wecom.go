package channels

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

const wecomDefaultWSURL = "wss://openws.work.weixin.qq.com"

type wecomFrame struct {
	Cmd     string `json:"cmd,omitempty"`
	Headers struct {
		ReqID string `json:"req_id"`
	} `json:"headers"`
	Body      json.RawMessage `json:"body,omitempty"`
	ErrorCode *int            `json:"errcode,omitempty"`
	ErrorMsg  string          `json:"errmsg,omitempty"`
}

func wecomWSURLFor(ch store.IMChannel) string {
	if u := strings.TrimSpace(ch.Config["ws_url"]); u != "" {
		return u
	}
	return wecomDefaultWSURL
}

func wecomWireID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func testWeCom(ctx context.Context, ch store.IMChannel) (string, error) {
	botID := strings.TrimSpace(ch.Config["bot_id"])
	secret := strings.TrimSpace(ch.Secrets["secret"])
	if botID == "" || secret == "" {
		return "", errors.New("请先填写企业微信智能机器人 Bot ID 与 Secret")
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, resp, err := dialer.DialContext(ctx, wecomWSURLFor(ch), http.Header{})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("连接企业微信长连接服务失败: %w", err)
	}
	defer func() { _ = conn.Close() }()

	authID := wecomWireID("auth_")
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if err := conn.WriteJSON(map[string]any{
		"cmd":     "aibot_subscribe",
		"headers": map[string]string{"req_id": authID},
		"body":    map[string]string{"bot_id": botID, "secret": secret},
	}); err != nil {
		return "", fmt.Errorf("发送企微订阅帧失败: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var ack wecomFrame
	if err := conn.ReadJSON(&ack); err != nil {
		return "", fmt.Errorf("等待企微鉴权响应失败: %w", err)
	}
	if ack.ErrorCode == nil || *ack.ErrorCode != 0 {
		msg := ack.ErrorMsg
		if msg == "" {
			msg = "Bot ID 或 Secret 不正确"
		}
		return "", fmt.Errorf("企业微信鉴权失败: %s", msg)
	}
	return botID, nil
}

func (m *Manager) runWeCom(ctx context.Context, ch store.IMChannel) error {
	botID := strings.TrimSpace(ch.Config["bot_id"])
	secret := strings.TrimSpace(ch.Secrets["secret"])
	if botID == "" || secret == "" {
		return errors.New("缺少企业微信智能机器人 Bot ID / Secret")
	}

	dialer := websocket.Dialer{HandshakeTimeout: 12 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, resp, err := dialer.DialContext(ctx, wecomWSURLFor(ch), http.Header{})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("连接企业微信长连接失败: %w", err)
	}
	defer func() { _ = conn.Close() }()

	var writeMu sync.Mutex
	writeFrame := func(cmd, reqID string, body any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		frame := map[string]any{
			"cmd":     cmd,
			"headers": map[string]string{"req_id": reqID},
		}
		if body != nil {
			frame["body"] = body
		}
		return conn.WriteJSON(frame)
	}

	authID := wecomWireID("auth_")
	if err := writeFrame("aibot_subscribe", authID, map[string]string{"bot_id": botID, "secret": secret}); err != nil {
		return fmt.Errorf("企业微信订阅发送失败: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var ack wecomFrame
	if err := conn.ReadJSON(&ack); err != nil || ack.ErrorCode == nil || *ack.ErrorCode != 0 {
		return errors.New("企业微信智能机器人鉴权失败（请核对 Bot ID 与 Secret）")
	}
	_ = conn.SetReadDeadline(time.Time{})

	m.setStatus(ch.ID, "connected", botID, "")

	stopCh := make(chan struct{})
	defer close(stopCh)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-stopCh:
				return
			case <-ticker.C:
				if err := writeFrame("ping", wecomWireID("ping_"), nil); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	conn.SetReadLimit(2 << 20)
	for {
		var f wecomFrame
		if err := conn.ReadJSON(&f); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("企业微信长连接已断开")
		}
		if f.Cmd == "aibot_event_callback" {
			var ev struct {
				Event struct {
					Type string `json:"eventtype"`
				} `json:"event"`
			}
			if json.Unmarshal(f.Body, &ev) == nil && ev.Event.Type == "disconnected_event" {
				return errors.New("企业微信连接被其他端接管")
			}
			continue
		}
		if f.Cmd != "aibot_msg_callback" {
			continue
		}
		var body struct {
			MsgID    string `json:"msgid"`
			AIBotID  string `json:"aibotid"`
			ChatType string `json:"chattype"` // single | group
			ChatID   string `json:"chatid"`
			MsgType  string `json:"msgtype"`
			From     struct {
				UserID string `json:"userid"`
			} `json:"from"`
			Text struct {
				Content string `json:"content"`
			} `json:"text"`
			Mixed json.RawMessage `json:"mixed"`
		}
		if json.Unmarshal(f.Body, &body) != nil || body.From.UserID == "" || body.From.UserID == botID {
			continue
		}
		text := strings.TrimSpace(body.Text.Content)
		if body.MsgType == "mixed" {
			var mixed struct {
				Items []struct {
					Type string `json:"msgtype"`
					Text struct {
						Content string `json:"content"`
					} `json:"text"`
				} `json:"msg_item"`
			}
			if json.Unmarshal(body.Mixed, &mixed) == nil {
				parts := []string{}
				for _, it := range mixed.Items {
					if it.Type == "text" && strings.TrimSpace(it.Text.Content) != "" {
						parts = append(parts, strings.TrimSpace(it.Text.Content))
					}
				}
				text = strings.Join(parts, "\n")
			}
		}
		if text == "" {
			continue
		}

		chatType := "direct"
		chatID := body.From.UserID
		if body.ChatType == "group" {
			chatType = "group"
			chatID = body.ChatID
		}
		reqID := f.Headers.ReqID
		in := InboundMessage{
			EventID:    body.MsgID,
			MessageID:  body.MsgID,
			ChatID:     chatID,
			ChatType:   chatType,
			SenderID:   body.From.UserID,
			SenderName: body.From.UserID,
			Text:       text,
			Mentioned:  true, // WeCom AI Bot only pushes directed/mentioned messages
		}
		go m.handleInbound(ctx, ch, in, func(_ context.Context, reply string) error {
			return writeFrame("aibot_respond_msg", reqID, map[string]any{
				"msgtype": "stream",
				"stream": map[string]any{
					"id":      wecomWireID("stream_"),
					"finish":  true,
					"content": reply,
				},
			})
		})
	}
}
