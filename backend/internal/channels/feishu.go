package channels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type quietLarkLogger struct{}

func (quietLarkLogger) Debug(context.Context, ...interface{}) {}
func (quietLarkLogger) Info(context.Context, ...interface{})  {}
func (quietLarkLogger) Warn(context.Context, ...interface{})  {}
func (quietLarkLogger) Error(context.Context, ...interface{}) {}

func lookupFeishuBotInfo(ctx context.Context, appID, appSecret string) (openID, botName string, err error) {
	if strings.TrimSpace(appID) == "" || strings.TrimSpace(appSecret) == "" {
		return "", "", errors.New("请先填写飞书 App ID 与 App Secret")
	}
	client := lark.NewClient(appID, appSecret, lark.WithLogger(quietLarkLogger{}), lark.WithReqTimeout(12*time.Second))
	resp, err := client.Get(ctx, "/open-apis/bot/v3/info", nil, larkcore.AccessTokenTypeTenant)
	if err != nil {
		return "", "", fmt.Errorf("连接飞书开放平台失败: %w", err)
	}
	var info struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Bot  struct {
			OpenID  string `json:"open_id"`
			AppName string `json:"app_name"`
		} `json:"bot"`
	}
	if err := json.Unmarshal(resp.RawBody, &info); err != nil {
		return "", "", errors.New("解析飞书机器人信息失败")
	}
	if info.Code != 0 || info.Bot.OpenID == "" {
		msg := info.Msg
		if msg == "" {
			msg = fmt.Sprintf("错误码 %d（请确认应用已开启机器人能力且凭证正确）", info.Code)
		}
		return "", "", errors.New("飞书鉴权失败: " + msg)
	}
	return info.Bot.OpenID, info.Bot.AppName, nil
}

func testFeishu(ctx context.Context, ch store.IMChannel) (string, error) {
	openID, appName, err := lookupFeishuBotInfo(ctx, ch.Config["app_id"], ch.Secrets["app_secret"])
	if err != nil {
		return "", err
	}
	if appName != "" {
		return fmt.Sprintf("%s (%s)", appName, openID), nil
	}
	return openID, nil
}

func (m *Manager) runFeishu(ctx context.Context, ch store.IMChannel) error {
	appID := strings.TrimSpace(ch.Config["app_id"])
	appSecret := strings.TrimSpace(ch.Secrets["app_secret"])
	botOpenID, appName, err := lookupFeishuBotInfo(ctx, appID, appSecret)
	if err != nil {
		return err
	}
	identity := botOpenID
	if appName != "" {
		identity = fmt.Sprintf("%s (%s)", appName, botOpenID)
	}

	api := lark.NewClient(appID, appSecret, lark.WithLogger(quietLarkLogger{}), lark.WithReqTimeout(15*time.Second))

	handler := dispatcher.NewEventDispatcher("", "").OnP2MessageReceiveV1(func(callCtx context.Context, e *larkim.P2MessageReceiveV1) error {
		if e == nil || e.Event == nil || e.Event.Message == nil || e.Event.Sender == nil || e.Event.Sender.SenderId == nil {
			return nil
		}
		if strVal(e.Event.Sender.SenderType) != "user" {
			return nil
		}
		msgObj := e.Event.Message
		chatType := strVal(msgObj.ChatType)
		if chatType == "p2p" {
			chatType = "direct"
		}
		msgID := strVal(msgObj.MessageId)
		chatID := strVal(msgObj.ChatId)
		msgType := strVal(msgObj.MessageType)
		rawContent := strVal(msgObj.Content)

		mentioned := false
		mentionKeys := []string{}
		for _, mn := range msgObj.Mentions {
			if mn == nil || mn.Id == nil {
				continue
			}
			if strVal(mn.Id.OpenId) == botOpenID {
				mentioned = true
				if k := strVal(mn.Key); k != "" {
					mentionKeys = append(mentionKeys, k)
				}
			}
		}

		text := extractFeishuText(msgType, rawContent, mentionKeys)
		if strings.TrimSpace(text) == "" {
			return nil
		}

		eventID := ""
		if e.EventV2Base != nil && e.EventV2Base.Header != nil {
			eventID = e.EventV2Base.Header.EventID
		}
		in := InboundMessage{
			EventID:   eventID,
			MessageID: msgID,
			ChatID:    chatID,
			ChatType:  chatType,
			SenderID:  strVal(e.Event.Sender.SenderId.OpenId),
			Text:      text,
			Mentioned: mentioned,
		}

		// Process asynchronously so Feishu WS event ACK returns immediately within 3s!
		go m.handleInbound(ctx, ch, in, func(rCtx context.Context, reply string) error {
			return sendFeishuReply(rCtx, api, msgID, chatID, reply)
		})
		return nil
	})

	wsClient := larkws.NewClient(
		appID,
		appSecret,
		larkws.WithEventHandler(handler),
		larkws.WithLogger(quietLarkLogger{}),
		larkws.WithOnReady(func() {
			m.setStatus(ch.ID, "connected", identity, "")
		}),
		larkws.WithOnReconnected(func() {
			m.setStatus(ch.ID, "connected", identity, "")
		}),
		larkws.WithOnDisconnected(func() {
			if ctx.Err() == nil {
				m.setStatus(ch.ID, "connecting", identity, "飞书长连接波动，重连中…")
			}
		}),
	)
	return wsClient.Start(ctx)
}

func sendFeishuReply(ctx context.Context, api *lark.Client, replyMsgID, chatID, text string) error {
	payload, _ := json.Marshal(map[string]any{
		"zh_cn": map[string]any{
			"content": [][]map[string]string{{{"tag": "md", "text": text}}},
		},
	})
	if replyMsgID != "" {
		resp, err := api.Im.Message.Reply(ctx, larkim.NewReplyMessageReqBuilder().
			MessageId(replyMsgID).
			Body(larkim.NewReplyMessageReqBodyBuilder().
				MsgType("post").
				Content(string(payload)).
				Build()).
			Build())
		if err != nil {
			return err
		}
		if !resp.Success() {
			return fmt.Errorf("feishu reply failed: code=%d msg=%s", resp.Code, resp.Msg)
		}
		return nil
	}
	resp, err := api.Im.Message.Create(ctx, larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("chat_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(chatID).
			MsgType("post").
			Content(string(payload)).
			Build()).
		Build())
	if err != nil {
		return err
	}
	if !resp.Success() {
		return fmt.Errorf("feishu send failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func extractFeishuText(msgType, raw string, stripMentionKeys []string) string {
	var text string
	switch msgType {
	case "text":
		var body struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(raw), &body) == nil {
			text = body.Text
		}
	case "post":
		var body struct {
			Title   string             `json:"title"`
			Content [][]map[string]any `json:"content"`
		}
		if json.Unmarshal([]byte(raw), &body) == nil {
			var parts []string
			if strings.TrimSpace(body.Title) != "" {
				parts = append(parts, body.Title)
			}
			for _, line := range body.Content {
				var lineBuf strings.Builder
				for _, el := range line {
					if t, _ := el["text"].(string); t != "" {
						lineBuf.WriteString(t)
					}
				}
				if s := strings.TrimSpace(lineBuf.String()); s != "" {
					parts = append(parts, s)
				}
			}
			text = strings.Join(parts, "\n")
		}
	}
	for _, k := range stripMentionKeys {
		text = strings.ReplaceAll(text, k, "")
	}
	return strings.TrimSpace(text)
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
