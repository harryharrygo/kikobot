package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

const (
	dingDefaultOrigin = "https://api.dingtalk.com"
	dingRobotTopic    = "/v1.0/im/bot/messages/get"
)

type dingFrame struct {
	Type    string            `json:"type"`
	Headers map[string]string `json:"headers"`
	Data    string            `json:"data"`
}

type dingBotMessage struct {
	SenderNick     string `json:"senderNick"`
	ChatTitle      string `json:"conversationTitle"`
	RobotCode      string `json:"robotCode"`
	SenderStaffID  string `json:"senderStaffId"`
	SenderID       string `json:"senderId"`
	ChatbotUserID  string `json:"chatbotUserId"`
	MsgID          string `json:"msgId"`
	ConversationID string `json:"conversationId"`
	ConvType       string `json:"conversationType"` // "1" direct, "2" group
	MsgType        string `json:"msgtype"`
	IsInAtList     bool   `json:"isInAtList"`
	SessionWebhook string `json:"sessionWebhook"`
	Text           struct {
		Content string `json:"content"`
	} `json:"text"`
	Content json.RawMessage `json:"content"`
}

func dingOriginFor(ch store.IMChannel) string {
	if o := strings.TrimRight(strings.TrimSpace(ch.Config["api_base"]), "/"); o != "" {
		return o
	}
	return dingDefaultOrigin
}

func dingFetchAccessToken(ctx context.Context, origin, clientID, clientSecret string) (string, error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(clientSecret) == "" {
		return "", errors.New("请先填写钉钉 Client ID 与 Client Secret")
	}
	body, _ := json.Marshal(map[string]string{
		"appKey":    clientID,
		"appSecret": clientSecret,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/v1.0/oauth2/accessToken", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接钉钉开放平台失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		AccessToken string `json:"accessToken"`
		Message     string `json:"message"`
		Code        string `json:"code"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 || out.AccessToken == "" {
		if out.Message != "" {
			return "", fmt.Errorf("钉钉鉴权失败: %s", out.Message)
		}
		return "", fmt.Errorf("钉钉鉴权失败 (HTTP %d)", resp.StatusCode)
	}
	return out.AccessToken, nil
}

func testDingTalk(ctx context.Context, ch store.IMChannel) (string, error) {
	clientID := strings.TrimSpace(ch.Config["client_id"])
	clientSecret := strings.TrimSpace(ch.Secrets["client_secret"])
	if _, err := dingFetchAccessToken(ctx, dingOriginFor(ch), clientID, clientSecret); err != nil {
		return "", err
	}
	return clientID, nil
}

func (m *Manager) runDingTalk(ctx context.Context, ch store.IMChannel) error {
	origin := dingOriginFor(ch)
	clientID := strings.TrimSpace(ch.Config["client_id"])
	clientSecret := strings.TrimSpace(ch.Secrets["client_secret"])
	if clientID == "" || clientSecret == "" {
		return errors.New("缺少钉钉 Client ID / Client Secret")
	}

	openBody, _ := json.Marshal(map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"ua":           "kikobot-local",
		"subscriptions": []map[string]string{
			{"type": "CALLBACK", "topic": dingRobotTopic},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/v1.0/gateway/connections/open", bytes.NewReader(openBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	httpCli := &http.Client{Timeout: 15 * time.Second}
	resp, err := httpCli.Do(req)
	if err != nil {
		return fmt.Errorf("获取钉钉 Stream 端点失败: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("钉钉 Stream 建连被拒绝 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var ep struct {
		Endpoint string `json:"endpoint"`
		Ticket   string `json:"ticket"`
	}
	if err := json.Unmarshal(raw, &ep); err != nil || ep.Endpoint == "" || ep.Ticket == "" {
		return errors.New("钉钉返回的 Stream 端点无效")
	}

	u, err := url.Parse(ep.Endpoint)
	if err != nil {
		return fmt.Errorf("无效的钉钉 Stream 地址: %w", err)
	}
	q := u.Query()
	q.Set("ticket", ep.Ticket)
	u.RawQuery = q.Encode()

	dialer := websocket.Dialer{HandshakeTimeout: 12 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, wsResp, err := dialer.DialContext(ctx, u.String(), nil)
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("连接钉钉 Stream WebSocket 失败: %w", err)
	}
	defer func() { _ = conn.Close() }()

	m.setStatus(ch.ID, "connected", clientID, "")

	pingDone := make(chan struct{})
	defer close(pingDone)
	var writeMu syncMutex
	go func() {
		ticker := time.NewTicker(12 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-pingDone:
				return
			case <-ticker.C:
				writeMu.Lock()
				err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
				writeMu.Unlock()
				if err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	conn.SetReadLimit(2 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	})

	for {
		var f dingFrame
		if err := conn.ReadJSON(&f); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("钉钉 Stream 连接已断开")
		}
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))

		if f.Type == "SYSTEM" {
			topic := f.Headers["topic"]
			if topic == "disconnect" {
				return errors.New("钉钉服务端要求断开重连")
			}
			if topic == "ping" {
				writeMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
				_ = conn.WriteJSON(map[string]any{"code": 200, "headers": f.Headers, "message": "OK", "data": f.Data})
				writeMu.Unlock()
			}
			continue
		}

		if f.Type != "CALLBACK" || f.Headers["topic"] != dingRobotTopic {
			continue
		}

		// ACK promptly so DingTalk doesn't retry the callback frame.
		writeMu.Lock()
		_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
		_ = conn.WriteJSON(map[string]any{
			"code": 200,
			"headers": map[string]string{
				"contentType": "application/json",
				"messageId":   f.Headers["messageId"],
			},
			"message": "OK",
			"data":    `{"response":{"status":"SUCCESS"}}`,
		})
		writeMu.Unlock()

		var dm dingBotMessage
		if json.Unmarshal([]byte(f.Data), &dm) != nil {
			continue
		}
		if dm.SenderID != "" && dm.SenderID == dm.ChatbotUserID {
			continue
		}
		text := extractDingText(dm)
		if text == "" {
			continue
		}
		chatType := "direct"
		if dm.ConvType == "2" {
			chatType = "group"
		}
		in := InboundMessage{
			EventID:    f.Headers["messageId"],
			MessageID:  dm.MsgID,
			ChatID:     dm.ConversationID,
			ChatType:   chatType,
			ChatTitle:  dm.ChatTitle,
			SenderID:   dm.SenderStaffID,
			SenderName: dm.SenderNick,
			Text:       text,
			Mentioned:  dm.IsInAtList || chatType == "direct",
		}
		webhook := strings.TrimSpace(dm.SessionWebhook)
		go m.handleInbound(ctx, ch, in, func(rCtx context.Context, reply string) error {
			return sendDingSessionWebhookReply(rCtx, webhook, reply)
		})
	}
}

func extractDingText(dm dingBotMessage) string {
	if dm.MsgType == "richText" {
		var rt struct {
			Items []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"richText"`
		}
		if json.Unmarshal(dm.Content, &rt) == nil {
			parts := make([]string, 0, len(rt.Items))
			for _, it := range rt.Items {
				if (it.Type == "" || it.Type == "text") && strings.TrimSpace(it.Text) != "" {
					parts = append(parts, strings.TrimSpace(it.Text))
				}
			}
			return strings.Join(parts, "\n")
		}
	}
	return strings.TrimSpace(dm.Text.Content)
}

func sendDingSessionWebhookReply(ctx context.Context, sessionWebhook, text string) error {
	if sessionWebhook == "" {
		return errors.New("缺少钉钉 sessionWebhook")
	}
	payload, _ := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": "KikoBot 回复",
			"text":  text,
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sessionWebhook, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("dingtalk reply HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// Local lightweight mutex alias to keep dingtalk.go self-contained.
type syncMutex struct{ ch chan struct{} }

func (m *syncMutex) Lock() {
	if m.ch == nil {
		m.ch = make(chan struct{}, 1)
	}
	m.ch <- struct{}{}
}

func (m *syncMutex) Unlock() {
	<-m.ch
}
