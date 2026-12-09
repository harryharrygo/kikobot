package connectors

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

const gmailAPIBase = "https://gmail.googleapis.com/gmail/v1"

func gmailMailConfig(c store.Connector) MailConfig {
	return MailConfig{
		Email:    strings.TrimSpace(c.Config["email"]),
		Username: strings.TrimSpace(c.Config["email"]),
		Password: strings.ReplaceAll(strings.TrimSpace(c.Secrets["app_password"]), " ", ""),
		IMAPHost: "imap.gmail.com",
		IMAPPort: 993,
		SMTPHost: "smtp.gmail.com",
		SMTPPort: 465,
	}
}

func (s *Service) ensureGmailAccessToken(ctx context.Context, c *store.Connector) (string, error) {
	token := strings.TrimSpace(c.Secrets["access_token"])
	expiryStr := strings.TrimSpace(c.Secrets["token_expiry"])
	if token != "" && expiryStr != "" {
		if exp, err := time.Parse(time.RFC3339, expiryStr); err == nil && time.Until(exp) > 2*time.Minute {
			return token, nil
		}
	}
	refresh := strings.TrimSpace(c.Secrets["refresh_token"])
	if refresh == "" {
		if token != "" {
			return token, nil
		}
		return "", errors.New("Gmail OAuth 尚未完成授权，请点击「前往 Google 授权」")
	}
	clientID := strings.TrimSpace(c.Config["client_id"])
	clientSecret := strings.TrimSpace(c.Secrets["client_secret"])
	if clientID == "" || clientSecret == "" {
		if app, appErr := s.store.GetOAuthApp("google"); appErr == nil && app.Configured {
			if clientID == "" {
				clientID = app.ClientID
			}
			if clientSecret == "" {
				clientSecret = app.ClientSecret
			}
		}
	}
	if clientID == "" || clientSecret == "" {
		return "", errors.New("缺少 Google OAuth 应用配置")
	}

	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("refresh_token", refresh)
	form.Set("grant_type", "refresh_token")

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("刷新 Google OAuth Token 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("刷新 Google Token 返回 HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return "", errors.New("Google 未返回有效的 access_token")
	}
	exp := time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second).Format(time.RFC3339)
	c.Secrets["access_token"] = tok.AccessToken
	c.Secrets["token_expiry"] = exp
	_ = s.store.UpdateConnectorRuntimeSecrets(c.ID, map[string]string{
		"access_token": tok.AccessToken,
		"token_expiry": exp,
	}, c.AccountLabel, "connected", "")
	return tok.AccessToken, nil
}

func (s *Service) gmailREST(ctx context.Context, c *store.Connector, method, path string, body any) ([]byte, error) {
	token, err := s.ensureGmailAccessToken(ctx, c)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, gmailAPIBase+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Gmail API HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	return raw, nil
}

func (s *Service) testGmail(ctx context.Context, c store.Connector) (accountLabel string, err error) {
	if c.AuthMode == "oauth" {
		raw, err := s.gmailREST(ctx, &c, http.MethodGet, "/users/me/profile", nil)
		if err != nil {
			return "", err
		}
		var prof struct {
			EmailAddress string `json:"emailAddress"`
		}
		_ = json.Unmarshal(raw, &prof)
		return prof.EmailAddress, nil
	}
	mc := gmailMailConfig(c)
	if mc.Email == "" || mc.Password == "" {
		return "", errors.New("请填写 Gmail 邮箱地址与 16 位应用专用密码")
	}
	if err := IMAPTest(ctx, mc); err != nil {
		return "", err
	}
	return mc.Email, nil
}

func (s *Service) registerGmailTools(srv *sdk.Server, c store.Connector) {
	type listArgs struct {
		Query      string `json:"query,omitempty" jsonschema:"搜索关键词或 Gmail 过滤条件，如 from:alice 或 is:unread"`
		UnreadOnly bool   `json:"unread_only,omitempty" jsonschema:"是否只返回未读邮件"`
		Limit      int    `json:"limit,omitempty" jsonschema:"返回条数，默认 10，最多 25"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "gmail_list_messages",
		Description: "列出或搜索 Gmail 邮件摘要（返回邮件 ID、主题、发件人、日期与未读状态）",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listArgs) (*sdk.CallToolResult, any, error) {
		limit := args.Limit
		if limit <= 0 || limit > 25 {
			limit = 10
		}
		if c.AuthMode != "oauth" {
			items, err := IMAPListMessages(ctx, gmailMailConfig(c), "INBOX", args.Query, args.UnreadOnly, limit)
			if err != nil {
				return toolErr(err)
			}
			return nil, map[string]any{"count": len(items), "messages": items}, nil
		}
		q := strings.TrimSpace(args.Query)
		if args.UnreadOnly && !strings.Contains(q, "is:unread") {
			q = strings.TrimSpace("is:unread " + q)
		}
		path := "/users/me/messages?maxResults=" + strconv.Itoa(limit)
		if q != "" {
			path += "&q=" + url.QueryEscape(q)
		}
		raw, err := s.gmailREST(ctx, &c, http.MethodGet, path, nil)
		if err != nil {
			return toolErr(err)
		}
		var listResp struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &listResp)
		out := make([]MailSummary, 0, len(listResp.Messages))
		for _, item := range listResp.Messages {
			mRaw, mErr := s.gmailREST(ctx, &c, http.MethodGet, "/users/me/messages/"+url.PathEscape(item.ID)+"?format=metadata&metadataHeaders=From&metadataHeaders=To&metadataHeaders=Subject&metadataHeaders=Date", nil)
			if mErr != nil {
				continue
			}
			var meta gmailMessagePayload
			_ = json.Unmarshal(mRaw, &meta)
			out = append(out, meta.toSummary())
		}
		return nil, map[string]any{"count": len(out), "messages": out}, nil
	})

	type getArgs struct {
		ID string `json:"id" jsonschema:"邮件 ID（由 gmail_list_messages 返回）"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "gmail_get_message",
		Description: "读取指定 Gmail 邮件的完整正文、发件人、收件人与附件列表",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args getArgs) (*sdk.CallToolResult, any, error) {
		if strings.TrimSpace(args.ID) == "" {
			return toolErr(errors.New("id 不能为空"))
		}
		if c.AuthMode != "oauth" {
			detail, err := IMAPGetMessage(ctx, gmailMailConfig(c), "INBOX", args.ID)
			if err != nil {
				return toolErr(err)
			}
			return nil, detail, nil
		}
		raw, err := s.gmailREST(ctx, &c, http.MethodGet, "/users/me/messages/"+url.PathEscape(args.ID)+"?format=full", nil)
		if err != nil {
			return toolErr(err)
		}
		var msg gmailMessagePayload
		_ = json.Unmarshal(raw, &msg)
		return nil, msg.toDetail(), nil
	})

	type sendArgs struct {
		To      string `json:"to" jsonschema:"收件人邮箱，多个用逗号分隔"`
		Cc      string `json:"cc,omitempty" jsonschema:"抄送邮箱，可选"`
		Subject string `json:"subject" jsonschema:"邮件主题"`
		Body    string `json:"body" jsonschema:"纯文本邮件正文"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "gmail_send_message",
		Description: "通过已连接的 Gmail 账号发送邮件",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args sendArgs) (*sdk.CallToolResult, any, error) {
		if strings.TrimSpace(args.To) == "" || strings.TrimSpace(args.Subject) == "" {
			return toolErr(errors.New("to 和 subject 不能为空"))
		}
		if c.AuthMode != "oauth" {
			if err := SMTPSendMessage(ctx, gmailMailConfig(c), args.To, args.Cc, args.Subject, args.Body); err != nil {
				return toolErr(err)
			}
			return nil, map[string]any{"sent": true, "to": args.To, "subject": args.Subject}, nil
		}
		var rawMsg bytes.Buffer
		fmt.Fprintf(&rawMsg, "To: %s\r\n", args.To)
		if strings.TrimSpace(args.Cc) != "" {
			fmt.Fprintf(&rawMsg, "Cc: %s\r\n", args.Cc)
		}
		fmt.Fprintf(&rawMsg, "Subject: %s\r\n", mime.BEncoding.Encode("utf-8", args.Subject))
		rawMsg.WriteString("Content-Type: text/plain; charset=UTF-8\r\n\r\n")
		rawMsg.WriteString(args.Body)
		encoded := base64.RawURLEncoding.EncodeToString(rawMsg.Bytes())
		resRaw, err := s.gmailREST(ctx, &c, http.MethodPost, "/users/me/messages/send", map[string]string{"raw": encoded})
		if err != nil {
			return toolErr(err)
		}
		var sent map[string]any
		_ = json.Unmarshal(resRaw, &sent)
		return nil, map[string]any{"sent": true, "id": sent["id"], "to": args.To, "subject": args.Subject}, nil
	})

	type emptyArgs struct{}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "gmail_list_labels",
		Description: "列出 Gmail 邮箱标签或文件夹",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyArgs) (*sdk.CallToolResult, any, error) {
		if c.AuthMode != "oauth" {
			folders, err := IMAPListFolders(ctx, gmailMailConfig(c))
			if err != nil {
				return toolErr(err)
			}
			return nil, map[string]any{"labels": folders}, nil
		}
		raw, err := s.gmailREST(ctx, &c, http.MethodGet, "/users/me/labels", nil)
		if err != nil {
			return toolErr(err)
		}
		var resp struct {
			Labels []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"labels"`
		}
		_ = json.Unmarshal(raw, &resp)
		return nil, map[string]any{"labels": resp.Labels}, nil
	})

	type markArgs struct {
		ID   string `json:"id" jsonschema:"邮件 ID"`
		Read bool   `json:"read" jsonschema:"true 表示标记为已读，false 表示标记为未读"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "gmail_mark_read",
		Description: "将指定 Gmail 邮件标记为已读或未读",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args markArgs) (*sdk.CallToolResult, any, error) {
		if c.AuthMode != "oauth" {
			if err := IMAPMarkRead(ctx, gmailMailConfig(c), "INBOX", args.ID, args.Read); err != nil {
				return toolErr(err)
			}
			return nil, map[string]any{"ok": true, "id": args.ID, "read": args.Read}, nil
		}
		payload := map[string][]string{}
		if args.Read {
			payload["removeLabelIds"] = []string{"UNREAD"}
		} else {
			payload["addLabelIds"] = []string{"UNREAD"}
		}
		if _, err := s.gmailREST(ctx, &c, http.MethodPost, "/users/me/messages/"+url.PathEscape(args.ID)+"/modify", payload); err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"ok": true, "id": args.ID, "read": args.Read}, nil
	})
}

type gmailPart struct {
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		Data string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

type gmailMessagePayload struct {
	ID       string    `json:"id"`
	Snippet  string    `json:"snippet"`
	LabelIDs []string  `json:"labelIds"`
	Payload  gmailPart `json:"payload"`
}

func (m gmailMessagePayload) header(name string) string {
	for _, h := range m.Payload.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func (m gmailMessagePayload) toSummary() MailSummary {
	unread := false
	for _, l := range m.LabelIDs {
		if l == "UNREAD" {
			unread = true
			break
		}
	}
	return MailSummary{
		ID:      m.ID,
		Subject: m.header("Subject"),
		From:    m.header("From"),
		To:      m.header("To"),
		Date:    m.header("Date"),
		Unread:  unread,
		Snippet: m.Snippet,
	}
}

func (m gmailMessagePayload) toDetail() MailDetail {
	plain, htmlTxt, atts := walkGmailPart(m.Payload)
	body := plain
	if strings.TrimSpace(body) == "" {
		body = stripHTMLTags(htmlTxt)
	}
	if strings.TrimSpace(body) == "" {
		body = m.Snippet
	}
	return MailDetail{
		ID:          m.ID,
		Subject:     m.header("Subject"),
		From:        m.header("From"),
		To:          m.header("To"),
		Cc:          m.header("Cc"),
		Date:        m.header("Date"),
		Body:        clampBody(body),
		Attachments: atts,
	}
}

func walkGmailPart(p gmailPart) (plain, htmlTxt string, atts []string) {
	if p.Filename != "" {
		atts = append(atts, p.Filename)
	}
	if p.Body.Data != "" {
		if dec, err := base64.RawURLEncoding.DecodeString(p.Body.Data); err == nil {
			if strings.HasPrefix(p.MimeType, "text/plain") {
				plain = string(dec)
			} else if strings.HasPrefix(p.MimeType, "text/html") {
				htmlTxt = string(dec)
			}
		}
	}
	for _, sub := range p.Parts {
		sp, sh, sa := walkGmailPart(sub)
		if plain == "" && sp != "" {
			plain = sp
		}
		if htmlTxt == "" && sh != "" {
			htmlTxt = sh
		}
		atts = append(atts, sa...)
	}
	return plain, htmlTxt, atts
}
