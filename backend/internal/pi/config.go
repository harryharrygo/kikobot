package pi

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Model describes the upstream LLM endpoint written into Pi's native models.json.
type Model struct {
	Protocol       string
	BaseURL        string
	ModelID        string
	APIKey         string
	SupportsImages bool
	ContextWindow  int
	MaxTokens      int
}

// MCPServerConfig represents one server entry inside Pi's native mcp.json.
type MCPServerConfig struct {
	Name        string
	Description string
	Transport   string // stdio | http
	Command     string
	Args        []string
	Env         map[string]string
	URL         string
	Headers     map[string]string
	Exposure    string // direct | codemode | deferred
	TimeoutSec  int
}

// Config configures one isolated Pi v1.5.2 RPC subprocess for a Bot conversation.
type Config struct {
	NodeBin       string
	PiEntry       string
	SessionDir    string // Durable directory storing session.json + sessions/*.jsonl
	RuntimeDir    string // Per-session agent config directory
	WorkDir       string // Actual local workspace directory passed as cmd.Dir
	SystemPrompt  string
	Model         Model
	ThinkingLevel string // off | minimal | low | medium | high
	Tools         []string
	SkillPaths    []string
	MCPServers    []MCPServerConfig
}

func (c Config) agentDir() string {
	return filepath.Join(c.RuntimeDir, "agent")
}

func (c Config) systemPromptPath() string {
	return filepath.Join(c.agentDir(), "system-prompt.md")
}

func (c Config) prepare() (env []string, args []string, err error) {
	if c.PiEntry == "" {
		return nil, nil, errors.New("pi CLI entry path is empty")
	}
	if !filepath.IsAbs(c.SessionDir) || !filepath.IsAbs(c.RuntimeDir) || !filepath.IsAbs(c.WorkDir) {
		return nil, nil, errors.New("pi session, runtime, and work directories must be absolute")
	}
	api, ok := map[string]string{
		"chat_completions":   "openai-completions",
		"openai_responses":   "openai-responses",
		"anthropic_messages": "anthropic-messages",
	}[c.Model.Protocol]
	if !ok || strings.TrimSpace(c.Model.ModelID) == "" || strings.TrimSpace(c.Model.BaseURL) == "" {
		return nil, nil, errors.New("invalid or incomplete model configuration")
	}

	if err := os.MkdirAll(c.agentDir(), 0o700); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(c.WorkDir, 0o755); err != nil {
		return nil, nil, err
	}

	thinking := strings.TrimSpace(c.ThinkingLevel)
	if thinking == "" {
		thinking = "off"
	}

	ctxWin := c.Model.ContextWindow
	if ctxWin <= 0 {
		ctxWin = 128000
	}
	maxTok := c.Model.MaxTokens
	if maxTok <= 0 {
		maxTok = 16384
	}

	settings := map[string]any{
		"defaultProvider":      "kikobot",
		"defaultModel":         c.Model.ModelID,
		"defaultThinkingLevel": thinking,
		"quietStartup":         true,
		"defaultProjectTrust":  "never",
		"enableSkillCommands":  len(c.SkillPaths) > 0,
		"packages":             []string{},
		"cacheWarming":         "off",
	}
	if len(c.Tools) > 0 {
		defaultTools := append([]string(nil), c.Tools...)
		if len(c.MCPServers) > 0 {
			defaultTools = append(defaultTools, "mcp__*")
		}
		settings["defaultTools"] = defaultTools
	} else {
		settings["defaultTools"] = []string{}
	}

	inputTypes := []string{"text"}
	if c.Model.SupportsImages {
		inputTypes = append(inputTypes, "image")
	}

	apiKeyRef := "$KIKOBOT_MODEL_KEY"
	if strings.TrimSpace(c.Model.APIKey) == "" {
		// Local models like Ollama often accept a dummy key when none is configured.
		apiKeyRef = "local-no-key"
	}
	provider := map[string]any{
		"baseUrl": nativeBaseURL(c.Model),
		"api":     api,
		"apiKey":  apiKeyRef,
		"models": []any{
			map[string]any{
				"id":            c.Model.ModelID,
				"name":          c.Model.ModelID,
				"reasoning":     thinking != "off",
				"input":         inputTypes,
				"contextWindow": ctxWin,
				"maxTokens":     maxTok,
				"cost": map[string]int{
					"input":      0,
					"output":     0,
					"cacheRead":  0,
					"cacheWrite": 0,
				},
			},
		},
	}

	mcpMap := map[string]any{}
	for _, srv := range c.MCPServers {
		entry := map[string]any{
			"enabled":  true,
			"exposure": srv.Exposure,
		}
		if srv.Exposure == "" {
			entry["exposure"] = "direct"
		}
		if srv.Description != "" {
			entry["description"] = srv.Description
		}
		if srv.TimeoutSec > 0 {
			entry["timeout"] = srv.TimeoutSec
		}
		switch srv.Transport {
		case "stdio":
			entry["command"] = srv.Command
			if len(srv.Args) > 0 {
				entry["args"] = srv.Args
			}
			if len(srv.Env) > 0 {
				entry["env"] = srv.Env
			}
		case "http":
			entry["url"] = srv.URL
			if len(srv.Headers) > 0 {
				entry["headers"] = srv.Headers
			}
		}
		mcpMap[srv.Name] = entry
	}

	files := map[string]any{
		"settings.json": settings,
		"models.json":   map[string]any{"providers": map[string]any{"kikobot": provider}},
		"mcp.json":      map[string]any{"mcpServers": mcpMap, "autoEnableCodemode": false},
	}
	for name, val := range files {
		raw, marshalErr := json.MarshalIndent(val, "", "  ")
		if marshalErr != nil {
			return nil, nil, marshalErr
		}
		if writeErr := os.WriteFile(filepath.Join(c.agentDir(), name), raw, 0o600); writeErr != nil {
			return nil, nil, writeErr
		}
	}

	sysPrompt := strings.TrimSpace(c.SystemPrompt)
	if sysPrompt == "" {
		sysPrompt = "你是 KikoBot 中的本地 AI 机器人，请简洁高效地协助用户完成任务。"
	}
	if err := os.WriteFile(c.systemPromptPath(), []byte(sysPrompt+"\n"), 0o600); err != nil {
		return nil, nil, err
	}

	// Build native Pi CLI args.
	args = append(args, "--mode", "rpc", "--no-skills", "--no-prompt-templates", "--no-extensions")
	if len(c.Tools) == 0 {
		args = append(args, "--no-builtin-tools")
	} else {
		toolList := append([]string(nil), c.Tools...)
		if len(mcpMap) > 0 {
			toolList = append(toolList, "mcp__*")
		}
		args = append(args, "--tools", strings.Join(toolList, ","))
	}
	if len(mcpMap) > 0 {
		args = append(args, "-e", "builtin:mcp")
	}
	for _, skillPath := range c.SkillPaths {
		if strings.TrimSpace(skillPath) != "" {
			args = append(args, "--skill", skillPath)
		}
	}
	args = append(args, "--system-prompt", c.systemPromptPath())

	// Inherit local developer environment so bash tools (git/python/go/etc.) work smoothly,
	// while overriding Pi's own directories and offline flags cleanly.
	baseEnv := os.Environ()
	overrides := map[string]string{
		"PI_CODING_AGENT_DIR":         c.agentDir(),
		"PI_CODING_AGENT_SESSION_DIR": filepath.Join(c.SessionDir, "sessions"),
		"PI_OFFLINE":                  "1",
		"PI_SKIP_VERSION_CHECK":       "1",
		"KIKOBOT_MODEL_KEY":           c.Model.APIKey,
	}
	if c.NodeBin != "" {
		nodeDir := filepath.Dir(c.NodeBin)
		curPath := os.Getenv("PATH")
		if !strings.HasPrefix(curPath, nodeDir+string(os.PathListSeparator)) {
			overrides["PATH"] = nodeDir + string(os.PathListSeparator) + curPath
		}
	}
	env = make([]string, 0, len(baseEnv)+len(overrides))
	for _, kv := range baseEnv {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			if _, replaced := overrides[kv[:idx]]; replaced {
				continue
			}
		}
		env = append(env, kv)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env, args, nil
}

// nativeBaseURL aligns user-supplied endpoints with Pi's SDK path conventions:
// - Bare origin (e.g. https://gateway.example.com) normalizes to /v1 for OpenAI protocols.
// - Anthropic SDK appends /v1/messages itself, so trailing /v1 is stripped.
func nativeBaseURL(m Model) string {
	u, err := url.Parse(strings.TrimSpace(m.BaseURL))
	if err != nil {
		return m.BaseURL
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.RawPath != "" {
		u.RawPath = strings.TrimRight(u.RawPath, "/")
	}
	if m.Protocol == "anthropic_messages" {
		u.Path = strings.TrimSuffix(u.Path, "/v1")
		if u.RawPath != "" {
			u.RawPath = strings.TrimSuffix(u.RawPath, "/v1")
		}
		return u.String()
	}
	if u.Path == "" {
		u.Path = "/v1"
	}
	return u.String()
}
