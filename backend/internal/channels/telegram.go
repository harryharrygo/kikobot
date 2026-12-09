package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

const tgDefaultBase = "https://api.telegram.org"

func tgBaseFor(ch store.IMChannel) string {
	if b := strings.TrimRight(strings.TrimSpace(ch.Config["api_base"]), "/"); b != "" {
		return b
	}
	return tgDefaultBase
}

func tgGetMe(ctx context.Context, base, token string) (username, firstName string, err error) {
	if strings.TrimSpace(token) == "" {
		return "", "", errors.New("请先填写 Telegram Bot Token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/bot%s/getMe", base, token), nil)
	if err != nil {
		return "", "", err
	}
	cli := &http.Client{Timeout: 12 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("连接 Telegram API 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &out) != nil || !out.OK {
		if out.Description != "" {
			return "", "", fmt.Errorf("Telegram 鉴权失败: %s", out.Description)
		}
		return "", "", fmt.Errorf("Telegram 鉴权失败 (HTTP %d)", resp.StatusCode)
	}
	return out.Result.Username, out.Result.FirstName, nil
}

func testTelegram(ctx context.Context, ch store.IMChannel) (string, error) {
	username, firstName, err := tgGetMe(ctx, tgBaseFor(ch), ch.Secrets["bot_token"])
	if err != nil {
		return "", err
	}
	if username != "" {
		return "@" + username, nil
	}
	return firstName, nil
}

func (m *Manager) runTelegram(ctx context.Context, ch store.IMChannel) error {
	base := tgBaseFor(ch)
	token := strings.TrimSpace(ch.Secrets["bot_token"])
	username, firstName, err := tgGetMe(ctx, base, token)
	if err != nil {
		return err
	}
	identity := firstName
	if username != "" {
		identity = "@" + username
	}
	m.setStatus(ch.ID, "connected", identity, "")

	cli := &http.Client{Timeout: 35 * time.Second}
	var offset int64 = 0

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pollURL := fmt.Sprintf("%s/bot%s/getUpdates?timeout=25&offset=%d", base, token, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return err
		}
		resp, err := cli.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("Telegram 轮询断开: %w", err)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()

		var updates struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
			Result      []struct {
				UpdateID int64 `json:"update_id"`
				Message  *struct {
					MessageID int64  `json:"message_id"`
					Text      string `json:"text"`
					Caption   string `json:"caption"`
					From      *struct {
						ID        int64  `json:"id"`
						IsBot     bool   `json:"is_bot"`
						FirstName string `json:"first_name"`
						Username  string `json:"username"`
					} `json:"from"`
					Chat struct {
						ID    int64  `json:"id"`
						Type  string `json:"type"` // private | group | supergroup
						Title string `json:"title"`
					} `json:"chat"`
				} `json:"message"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &updates) != nil || !updates.OK {
			if updates.Description != "" {
				return fmt.Errorf("Telegram getUpdates 错误: %s", updates.Description)
			}
			return fmt.Errorf("Telegram getUpdates HTTP %d", resp.StatusCode)
		}

		for _, u := range updates.Result {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.Message == nil {
				continue
			}
			msg := u.Message
			if msg.From != nil && msg.From.IsBot {
				continue
			}
			text := strings.TrimSpace(msg.Text)
			if text == "" {
				text = strings.TrimSpace(msg.Caption)
			}
			if text == "" {
				continue
			}

			chatType := "direct"
			if msg.Chat.Type == "group" || msg.Chat.Type == "supergroup" {
				chatType = "group"
			}
			mentioned := chatType == "direct"
			if username != "" {
				atTag := "@" + username
				if strings.Contains(strings.ToLower(text), strings.ToLower(atTag)) {
					mentioned = true
					// Strip @botusername cleanly from prompt.
					idx := strings.Index(strings.ToLower(text), strings.ToLower(atTag))
					if idx >= 0 {
						text = strings.TrimSpace(text[:idx] + text[idx+len(atTag):])
					}
				}
			}

			senderName := ""
			senderID := ""
			if msg.From != nil {
				senderID = strconv.FormatInt(msg.From.ID, 10)
				senderName = strings.TrimSpace(msg.From.FirstName)
				if senderName == "" {
					senderName = msg.From.Username
				}
			}

			chatIDNum := msg.Chat.ID
			replyToID := msg.MessageID
			in := InboundMessage{
				EventID:    fmt.Sprintf("tg_%d", u.UpdateID),
				MessageID:  strconv.FormatInt(msg.MessageID, 10),
				ChatID:     strconv.FormatInt(chatIDNum, 10),
				ChatType:   chatType,
				ChatTitle:  msg.Chat.Title,
				SenderID:   senderID,
				SenderName: senderName,
				Text:       text,
				Mentioned:  mentioned,
			}
			go m.handleInbound(ctx, ch, in, func(rCtx context.Context, reply string) error {
				return sendTelegramReply(rCtx, base, token, chatIDNum, replyToID, reply)
			})
		}
	}
}

func sendTelegramReply(ctx context.Context, base, token string, chatID, replyToMsgID int64, text string) error {
	// Telegram limits each message to 4096 UTF-8 chars; split cleanly if longer.
	chunks := splitTelegramChunks(text, 3900)
	cli := &http.Client{Timeout: 15 * time.Second}
	for i, chunk := range chunks {
		bodyMap := map[string]any{
			"chat_id": chatID,
			"text":    chunk,
		}
		if i == 0 && replyToMsgID > 0 {
			bodyMap["reply_to_message_id"] = replyToMsgID
		}
		raw, _ := json.Marshal(bodyMap)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendMessage", base, token), bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli.Do(req)
		if err != nil {
			return err
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("telegram sendMessage HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
	}
	return nil
}

func splitTelegramChunks(s string, maxRunes int) []string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return []string{s}
	}
	var out []string
	for len(runes) > 0 {
		n := maxRunes
		if n > len(runes) {
			n = len(runes)
		}
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return out
}
