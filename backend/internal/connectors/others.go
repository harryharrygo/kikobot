package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

// ---------- Generic Email (IMAP / SMTP) ----------

func genericMailConfig(c store.Connector) MailConfig {
	imapPort, _ := strconv.Atoi(strings.TrimSpace(c.Config["imap_port"]))
	if imapPort <= 0 {
		imapPort = 993
	}
	smtpPort, _ := strconv.Atoi(strings.TrimSpace(c.Config["smtp_port"]))
	if smtpPort <= 0 {
		smtpPort = 465
	}
	return MailConfig{
		Email:    strings.TrimSpace(c.Config["email"]),
		Username: strings.TrimSpace(c.Config["username"]),
		Password: strings.TrimSpace(c.Secrets["password"]),
		IMAPHost: strings.TrimSpace(c.Config["imap_host"]),
		IMAPPort: imapPort,
		SMTPHost: strings.TrimSpace(c.Config["smtp_host"]),
		SMTPPort: smtpPort,
	}
}

func (s *Service) testGenericEmail(ctx context.Context, c store.Connector) (string, error) {
	mc := genericMailConfig(c)
	if mc.Email == "" || mc.IMAPHost == "" || mc.Password == "" {
		return "", errors.New("请填写邮箱地址、IMAP 服务器与授权码/密码")
	}
	if err := IMAPTest(ctx, mc); err != nil {
		return "", err
	}
	return mc.Email, nil
}

func (s *Service) registerGenericEmailTools(srv *sdk.Server, c store.Connector) {
	mc := genericMailConfig(c)

	type listArgs struct {
		Folder     string `json:"folder,omitempty" jsonschema:"邮箱文件夹，默认 INBOX"`
		Query      string `json:"query,omitempty" jsonschema:"搜索关键词，可选"`
		UnreadOnly bool   `json:"unread_only,omitempty" jsonschema:"仅列出未读邮件"`
		Limit      int    `json:"limit,omitempty" jsonschema:"返回数量，默认 10"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "email_list_messages",
		Description: "列出已连接邮箱的邮件摘要列表",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listArgs) (*sdk.CallToolResult, any, error) {
		items, err := IMAPListMessages(ctx, mc, args.Folder, args.Query, args.UnreadOnly, args.Limit)
		if err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"count": len(items), "messages": items}, nil
	})

	type getArgs struct {
		Folder string `json:"folder,omitempty" jsonschema:"文件夹，默认 INBOX"`
		ID     string `json:"id" jsonschema:"邮件 UID"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "email_get_message",
		Description: "读取指定 UID 邮件的完整正文",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args getArgs) (*sdk.CallToolResult, any, error) {
		detail, err := IMAPGetMessage(ctx, mc, args.Folder, args.ID)
		if err != nil {
			return toolErr(err)
		}
		return nil, detail, nil
	})

	type sendArgs struct {
		To      string `json:"to" jsonschema:"收件人邮箱"`
		Cc      string `json:"cc,omitempty" jsonschema:"抄送，可选"`
		Subject string `json:"subject" jsonschema:"邮件主题"`
		Body    string `json:"body" jsonschema:"邮件正文"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "email_send_message",
		Description: "通过已连接邮箱的 SMTP 服务器发送邮件",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args sendArgs) (*sdk.CallToolResult, any, error) {
		if mc.SMTPHost == "" {
			return toolErr(errors.New("未配置 SMTP 服务器"))
		}
		if err := SMTPSendMessage(ctx, mc, args.To, args.Cc, args.Subject, args.Body); err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"sent": true, "to": args.To, "subject": args.Subject}, nil
	})

	type emptyArgs struct{}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "email_list_folders",
		Description: "列出邮箱文件夹",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyArgs) (*sdk.CallToolResult, any, error) {
		folders, err := IMAPListFolders(ctx, mc)
		if err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"folders": folders}, nil
	})
}

// ---------- Notion ----------

func (s *Service) notionAPI(ctx context.Context, c store.Connector, method, path string, body any) ([]byte, error) {
	token := strings.TrimSpace(c.Secrets["token"])
	if token == "" {
		return nil, errors.New("Notion Token 未配置")
	}
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.notion.com/v1"+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Notion-Version", "2022-06-28")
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
		return nil, fmt.Errorf("Notion API HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	return raw, nil
}

func (s *Service) testNotion(ctx context.Context, c store.Connector) (string, error) {
	raw, err := s.notionAPI(ctx, c, http.MethodGet, "/users/me", nil)
	if err != nil {
		return "", err
	}
	var me struct {
		Name string `json:"name"`
		Bot  struct {
			WorkspaceName string `json:"workspace_name"`
		} `json:"bot"`
	}
	_ = json.Unmarshal(raw, &me)
	if me.Bot.WorkspaceName != "" {
		return me.Bot.WorkspaceName, nil
	}
	if me.Name != "" {
		return me.Name, nil
	}
	return "Notion Workspace", nil
}

func (s *Service) registerNotionTools(srv *sdk.Server, c store.Connector) {
	type searchArgs struct {
		Query string `json:"query,omitempty" jsonschema:"搜索关键词"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回数量，默认 10"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "notion_search",
		Description: "搜索获权访问的 Notion 页面和数据库",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args searchArgs) (*sdk.CallToolResult, any, error) {
		payload := map[string]any{"page_size": clampLimit(args.Limit, 10, 30)}
		if strings.TrimSpace(args.Query) != "" {
			payload["query"] = strings.TrimSpace(args.Query)
		}
		raw, err := s.notionAPI(ctx, c, http.MethodPost, "/search", payload)
		if err != nil {
			return toolErr(err)
		}
		var resp struct {
			Results []map[string]any `json:"results"`
		}
		_ = json.Unmarshal(raw, &resp)
		items := make([]map[string]any, 0, len(resp.Results))
		for _, r := range resp.Results {
			items = append(items, map[string]any{
				"id":               r["id"],
				"object":           r["object"],
				"title":            extractNotionTitle(r),
				"url":              r["url"],
				"last_edited_time": r["last_edited_time"],
			})
		}
		return nil, map[string]any{"count": len(items), "items": items}, nil
	})

	type pageIDArgs struct {
		PageID string `json:"page_id" jsonschema:"Notion 页面 ID"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "notion_get_page",
		Description: "读取 Notion 页面标题与正文文本块",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args pageIDArgs) (*sdk.CallToolResult, any, error) {
		pRaw, err := s.notionAPI(ctx, c, http.MethodGet, "/pages/"+url.PathEscape(args.PageID), nil)
		if err != nil {
			return toolErr(err)
		}
		var page map[string]any
		_ = json.Unmarshal(pRaw, &page)
		bRaw, err := s.notionAPI(ctx, c, http.MethodGet, "/blocks/"+url.PathEscape(args.PageID)+"/children?page_size=100", nil)
		if err != nil {
			return toolErr(err)
		}
		var blocksResp struct {
			Results []map[string]any `json:"results"`
		}
		_ = json.Unmarshal(bRaw, &blocksResp)
		var lines []string
		for _, blk := range blocksResp.Results {
			if txt := extractNotionBlockText(blk); txt != "" {
				lines = append(lines, txt)
			}
		}
		return nil, map[string]any{
			"id":      page["id"],
			"title":   extractNotionTitle(page),
			"url":     page["url"],
			"content": clampBody(strings.Join(lines, "\n")),
		}, nil
	})

	type createPageArgs struct {
		ParentPageID string `json:"parent_page_id" jsonschema:"父页面 ID"`
		Title        string `json:"title" jsonschema:"新页面标题"`
		Content      string `json:"content,omitempty" jsonschema:"页面正文（按换行切分为段落）"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "notion_create_page",
		Description: "在指定父页面下创建新的 Notion 页面",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args createPageArgs) (*sdk.CallToolResult, any, error) {
		payload := map[string]any{
			"parent": map[string]string{"page_id": args.ParentPageID},
			"properties": map[string]any{
				"title": map[string]any{
					"title": []map[string]any{
						{"text": map[string]string{"content": args.Title}},
					},
				},
			},
			"children": notionParagraphBlocks(args.Content),
		}
		raw, err := s.notionAPI(ctx, c, http.MethodPost, "/pages", payload)
		if err != nil {
			return toolErr(err)
		}
		var created map[string]any
		_ = json.Unmarshal(raw, &created)
		return nil, map[string]any{"id": created["id"], "url": created["url"]}, nil
	})

	type appendArgs struct {
		PageID  string `json:"page_id" jsonschema:"目标页面 ID"`
		Content string `json:"content" jsonschema:"要追加的文本内容"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "notion_append_blocks",
		Description: "向已有 Notion 页面末尾追加段落内容",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args appendArgs) (*sdk.CallToolResult, any, error) {
		blocks := notionParagraphBlocks(args.Content)
		if len(blocks) == 0 {
			return toolErr(errors.New("content 不能为空"))
		}
		_, err := s.notionAPI(ctx, c, http.MethodPatch, "/blocks/"+url.PathEscape(args.PageID)+"/children", map[string]any{"children": blocks})
		if err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"ok": true, "appended_blocks": len(blocks)}, nil
	})

	type queryDBArgs struct {
		DatabaseID string `json:"database_id" jsonschema:"Notion Database ID"`
		Limit      int    `json:"limit,omitempty" jsonschema:"返回条数，默认 20"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "notion_query_database",
		Description: "查询 Notion 数据库记录列表",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args queryDBArgs) (*sdk.CallToolResult, any, error) {
		raw, err := s.notionAPI(ctx, c, http.MethodPost, "/databases/"+url.PathEscape(args.DatabaseID)+"/query", map[string]any{"page_size": clampLimit(args.Limit, 20, 50)})
		if err != nil {
			return toolErr(err)
		}
		var resp struct {
			Results []map[string]any `json:"results"`
		}
		_ = json.Unmarshal(raw, &resp)
		items := make([]map[string]any, 0, len(resp.Results))
		for _, r := range resp.Results {
			items = append(items, map[string]any{
				"id":    r["id"],
				"title": extractNotionTitle(r),
				"url":   r["url"],
			})
		}
		return nil, map[string]any{"count": len(items), "items": items}, nil
	})
}

func notionParagraphBlocks(content string) []map[string]any {
	var blocks []map[string]any
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		blocks = append(blocks, map[string]any{
			"object": "block",
			"type":   "paragraph",
			"paragraph": map[string]any{
				"rich_text": []map[string]any{
					{"type": "text", "text": map[string]string{"content": trimmed}},
				},
			},
		})
	}
	return blocks
}

func extractNotionTitle(obj map[string]any) string {
	if titleArr, ok := obj["title"].([]any); ok {
		if s := joinRichText(titleArr); s != "" {
			return s
		}
	}
	if props, ok := obj["properties"].(map[string]any); ok {
		for _, v := range props {
			pm, _ := v.(map[string]any)
			if pm["type"] == "title" {
				if arr, ok := pm["title"].([]any); ok {
					return joinRichText(arr)
				}
			}
		}
	}
	return ""
}

func extractNotionBlockText(blk map[string]any) string {
	t, _ := blk["type"].(string)
	inner, ok := blk[t].(map[string]any)
	if !ok {
		return ""
	}
	if arr, ok := inner["rich_text"].([]any); ok {
		return joinRichText(arr)
	}
	return ""
}

func joinRichText(arr []any) string {
	var b strings.Builder
	for _, item := range arr {
		m, _ := item.(map[string]any)
		if pt, ok := m["plain_text"].(string); ok {
			b.WriteString(pt)
		}
	}
	return b.String()
}

// ---------- Slack ----------

func (s *Service) slackAPI(ctx context.Context, c store.Connector, method, endpoint string, body any) (map[string]any, error) {
	token := strings.TrimSpace(c.Secrets["token"])
	if token == "" {
		return nil, errors.New("Slack Bot Token 未配置")
	}
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://slack.com/api/"+endpoint, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("Slack 响应解析失败 (HTTP %d)", resp.StatusCode)
	}
	if okVal, _ := out["ok"].(bool); !okVal {
		return nil, fmt.Errorf("Slack API 错误: %v", out["error"])
	}
	return out, nil
}

func (s *Service) testSlack(ctx context.Context, c store.Connector) (string, error) {
	res, err := s.slackAPI(ctx, c, http.MethodPost, "auth.test", map[string]any{})
	if err != nil {
		return "", err
	}
	team, _ := res["team"].(string)
	user, _ := res["user"].(string)
	if team != "" && user != "" {
		return fmt.Sprintf("%s (@%s)", team, user), nil
	}
	return team + user, nil
}

func (s *Service) registerSlackTools(srv *sdk.Server, c store.Connector) {
	type listChArgs struct {
		Limit int `json:"limit,omitempty" jsonschema:"返回频道数，默认 30"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "slack_list_channels",
		Description: "列出可访问的 Slack 频道列表",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listChArgs) (*sdk.CallToolResult, any, error) {
		res, err := s.slackAPI(ctx, c, http.MethodGet, fmt.Sprintf("conversations.list?limit=%d&types=public_channel,private_channel", clampLimit(args.Limit, 30, 100)), nil)
		if err != nil {
			return toolErr(err)
		}
		chs, _ := res["channels"].([]any)
		out := make([]map[string]any, 0, len(chs))
		for _, item := range chs {
			m, _ := item.(map[string]any)
			out = append(out, map[string]any{
				"id":          m["id"],
				"name":        m["name"],
				"is_private":  m["is_private"],
				"num_members": m["num_members"],
			})
		}
		return nil, map[string]any{"count": len(out), "channels": out}, nil
	})

	type readArgs struct {
		Channel string `json:"channel" jsonschema:"频道 ID，如 C01234567"`
		Limit   int    `json:"limit,omitempty" jsonschema:"消息数，默认 20"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "slack_read_messages",
		Description: "读取指定 Slack 频道的最近消息",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args readArgs) (*sdk.CallToolResult, any, error) {
		res, err := s.slackAPI(ctx, c, http.MethodGet, fmt.Sprintf("conversations.history?channel=%s&limit=%d", url.QueryEscape(args.Channel), clampLimit(args.Limit, 20, 50)), nil)
		if err != nil {
			return toolErr(err)
		}
		msgs, _ := res["messages"].([]any)
		out := make([]map[string]any, 0, len(msgs))
		for _, item := range msgs {
			m, _ := item.(map[string]any)
			out = append(out, map[string]any{
				"ts":   m["ts"],
				"user": m["user"],
				"text": m["text"],
			})
		}
		return nil, map[string]any{"count": len(out), "messages": out}, nil
	})

	type sendArgs struct {
		Channel string `json:"channel" jsonschema:"目标频道 ID"`
		Text    string `json:"text" jsonschema:"消息内容"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "slack_send_message",
		Description: "向指定 Slack 频道发送消息",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args sendArgs) (*sdk.CallToolResult, any, error) {
		res, err := s.slackAPI(ctx, c, http.MethodPost, "chat.postMessage", map[string]string{
			"channel": args.Channel,
			"text":    args.Text,
		})
		if err != nil {
			return toolErr(err)
		}
		return nil, map[string]any{"ok": true, "channel": res["channel"], "ts": res["ts"]}, nil
	})

	type searchArgs struct {
		Query string `json:"query" jsonschema:"搜索关键词"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回数量，默认 10"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "slack_search_messages",
		Description: "按关键词搜索 Slack 消息",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args searchArgs) (*sdk.CallToolResult, any, error) {
		res, err := s.slackAPI(ctx, c, http.MethodGet, fmt.Sprintf("search.messages?query=%s&count=%d", url.QueryEscape(args.Query), clampLimit(args.Limit, 10, 30)), nil)
		if err != nil {
			return toolErr(err)
		}
		return nil, res["messages"], nil
	})
}

// ---------- Tavily Web Search ----------

func (s *Service) tavilyCall(ctx context.Context, c store.Connector, endpoint string, payload map[string]any) (map[string]any, error) {
	key := strings.TrimSpace(c.Secrets["api_key"])
	if key == "" {
		return nil, errors.New("Tavily API Key 未配置")
	}
	payload["api_key"] = key
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.tavily.com/"+endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Tavily HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func (s *Service) testTavily(ctx context.Context, c store.Connector) (string, error) {
	_, err := s.tavilyCall(ctx, c, "search", map[string]any{
		"query":       "hello",
		"max_results": 1,
	})
	if err != nil {
		return "", err
	}
	return "Tavily Search API", nil
}

func (s *Service) registerTavilyTools(srv *sdk.Server, c store.Connector) {
	type searchArgs struct {
		Query      string `json:"query" jsonschema:"搜索查询词"`
		MaxResults int    `json:"max_results,omitempty" jsonschema:"返回条数，默认 5"`
		Topic      string `json:"topic,omitempty" jsonschema:"general 或 news，默认 general"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "tavily_search",
		Description: "实时联网搜索资讯与网页内容，返回摘要与来源链接",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args searchArgs) (*sdk.CallToolResult, any, error) {
		topic := args.Topic
		if topic == "" {
			topic = "general"
		}
		res, err := s.tavilyCall(ctx, c, "search", map[string]any{
			"query":          args.Query,
			"max_results":    clampLimit(args.MaxResults, 5, 10),
			"topic":          topic,
			"include_answer": true,
		})
		if err != nil {
			return toolErr(err)
		}
		return nil, res, nil
	})

	type extractArgs struct {
		URLs []string `json:"urls" jsonschema:"需要提取正文的一个或多个 URL"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "tavily_extract",
		Description: "提取指定网页的正文文本",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args extractArgs) (*sdk.CallToolResult, any, error) {
		if len(args.URLs) == 0 {
			return toolErr(errors.New("urls 不能为空"))
		}
		res, err := s.tavilyCall(ctx, c, "extract", map[string]any{"urls": args.URLs})
		if err != nil {
			return toolErr(err)
		}
		return nil, res, nil
	})
}
