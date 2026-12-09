package modeltest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ProbeRequest struct {
	Protocol string
	BaseURL  string
	ModelID  string
	APIKey   string
}

type ProbeResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	Message   string `json:"message"`
	Reply     string `json:"reply,omitempty"`
}

func normalizeEndpointBase(protocol, rawBase string) string {
	trimmed := strings.TrimSpace(rawBase)
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return strings.TrimRight(trimmed, "/")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if protocol == "anthropic_messages" {
		u.Path = strings.TrimSuffix(u.Path, "/v1")
		return u.String()
	}
	if u.Path == "" {
		u.Path = "/v1"
	}
	return u.String()
}

// Probe performs a minimal real completion call against the configured model endpoint.
func Probe(ctx context.Context, req ProbeRequest) ProbeResult {
	start := time.Now()
	client := &http.Client{Timeout: 25 * time.Second}

	base := normalizeEndpointBase(req.Protocol, req.BaseURL)
	if base == "" || strings.TrimSpace(req.ModelID) == "" {
		return ProbeResult{OK: false, Message: "API 地址或 Model ID 不能为空"}
	}

	var endpoint string
	var body map[string]any
	headers := map[string]string{
		"Content-Type": "application/json",
	}

	switch req.Protocol {
	case "chat_completions":
		endpoint = base + "/chat/completions"
		if req.APIKey != "" {
			headers["Authorization"] = "Bearer " + req.APIKey
		}
		body = map[string]any{
			"model":  req.ModelID,
			"stream": false,
			"messages": []map[string]string{
				{"role": "user", "content": "Reply with OK"},
			},
			"max_tokens": 16,
		}
	case "openai_responses":
		endpoint = base + "/responses"
		if req.APIKey != "" {
			headers["Authorization"] = "Bearer " + req.APIKey
		}
		body = map[string]any{
			"model":             req.ModelID,
			"stream":            false,
			"input":             "Reply with OK",
			"max_output_tokens": 16,
		}
	case "anthropic_messages":
		endpoint = base + "/v1/messages"
		if req.APIKey != "" {
			headers["x-api-key"] = req.APIKey
		}
		headers["anthropic-version"] = "2023-06-01"
		body = map[string]any{
			"model":      req.ModelID,
			"stream":     false,
			"max_tokens": 16,
			"messages": []map[string]string{
				{"role": "user", "content": "Reply with OK"},
			},
		}
	default:
		return ProbeResult{OK: false, Message: fmt.Sprintf("不支持的协议: %s", req.Protocol)}
	}

	payload, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ProbeResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Message: "构造请求失败: " + err.Error()}
	}
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return ProbeResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Message: "连接失败: " + err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	latency := time.Since(start).Milliseconds()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		excerpt := strings.TrimSpace(string(raw))
		if len(excerpt) > 240 {
			excerpt = excerpt[:240] + "…"
		}
		return ProbeResult{
			OK:        false,
			LatencyMs: latency,
			Message:   fmt.Sprintf("HTTP %d (%s): %s", resp.StatusCode, endpoint, excerpt),
		}
	}

	reply, valid := validateReply(req.Protocol, raw)
	if !valid {
		ct := resp.Header.Get("Content-Type")
		return ProbeResult{
			OK:        false,
			LatencyMs: latency,
			Message:   fmt.Sprintf("接口 %s 返回了非模型协议响应（Content-Type: %s），请检查 Base URL 路径与协议类型", endpoint, ct),
		}
	}
	msg := fmt.Sprintf("连接成功（%d ms）", latency)
	if reply != "" {
		msg = fmt.Sprintf("连接成功（%d ms），模型回复：%s", latency, reply)
	}
	return ProbeResult{
		OK:        true,
		LatencyMs: latency,
		Message:   msg,
		Reply:     reply,
	}
}

func validateReply(protocol string, raw []byte) (string, bool) {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return "", false
	}
	switch protocol {
	case "chat_completions":
		choices, ok := data["choices"].([]any)
		if !ok || len(choices) == 0 {
			return "", false
		}
		first, ok := choices[0].(map[string]any)
		if !ok {
			return "", false
		}
		msg, ok := first["message"].(map[string]any)
		if !ok {
			return "", false
		}
		if content, ok := msg["content"].(string); ok {
			return clampSnippet(content), true
		}
		if rc, ok := msg["reasoning_content"].(string); ok && rc != "" {
			return clampSnippet(rc), true
		}
		return "", true
	case "openai_responses":
		if outText, ok := data["output_text"].(string); ok && outText != "" {
			return clampSnippet(outText), true
		}
		output, ok := data["output"].([]any)
		if !ok {
			return "", false
		}
		for _, item := range output {
			m, _ := item.(map[string]any)
			content, _ := m["content"].([]any)
			for _, c := range content {
				cm, _ := c.(map[string]any)
				if txt, ok := cm["text"].(string); ok && txt != "" {
					return clampSnippet(txt), true
				}
			}
		}
		return "", len(output) > 0
	case "anthropic_messages":
		content, ok := data["content"].([]any)
		if !ok {
			return "", false
		}
		for _, c := range content {
			cm, _ := c.(map[string]any)
			if txt, ok := cm["text"].(string); ok && txt != "" {
				return clampSnippet(txt), true
			}
		}
		return "", len(content) > 0
	}
	return "", false
}

func clampSnippet(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return s
}
