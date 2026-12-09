package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPrepareGeneratesNativePiFiles(t *testing.T) {
	tmp := t.TempDir()
	sessionDir := filepath.Join(tmp, "session")
	runtimeDir := filepath.Join(tmp, "runtime")
	workDir := filepath.Join(tmp, "work")
	skillDir := filepath.Join(tmp, "my-skill")
	_ = os.MkdirAll(sessionDir, 0o700)
	_ = os.MkdirAll(skillDir, 0o755)

	cfg := Config{
		NodeBin:       "/usr/bin/node",
		PiEntry:       "/opt/pi/cli.js",
		SessionDir:    sessionDir,
		RuntimeDir:    runtimeDir,
		WorkDir:       workDir,
		SystemPrompt:  "你是 Kiko",
		ThinkingLevel: "medium",
		Tools:         []string{"read", "bash", "write"},
		SkillPaths:    []string{skillDir},
		Model: Model{
			Protocol:       "anthropic_messages",
			BaseURL:        "https://api.anthropic.com/v1/",
			ModelID:        "claude-sonnet-4-5",
			APIKey:         "sk-ant-test",
			SupportsImages: true,
		},
		MCPServers: []MCPServerConfig{
			{
				Name:      "docs",
				Transport: "http",
				URL:       "https://example.com/mcp",
				Exposure:  "direct",
			},
		},
	}

	env, args, err := cfg.prepare()
	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}

	joinedArgs := strings.Join(args, " ")
	for _, want := range []string{"--mode rpc", "--tools read,bash,write,mcp__*", "-e builtin:mcp", "--skill " + skillDir, "--system-prompt"} {
		if !strings.Contains(joinedArgs, want) {
			t.Fatalf("expected %q in cli args %q", want, joinedArgs)
		}
	}

	// Verify Anthropic baseUrl stripped trailing /v1.
	modelsRaw, err := os.ReadFile(filepath.Join(runtimeDir, "agent", "models.json"))
	if err != nil {
		t.Fatalf("read models.json: %v", err)
	}
	var modelsJSON map[string]any
	if err := json.Unmarshal(modelsRaw, &modelsJSON); err != nil {
		t.Fatalf("parse models.json: %v", err)
	}
	if strings.Contains(string(modelsRaw), "sk-ant-test") {
		t.Fatalf("raw API key must not be persisted into models.json")
	}
	if !strings.Contains(string(modelsRaw), `"baseUrl": "https://api.anthropic.com"`) {
		t.Fatalf("expected anthropic baseUrl without /v1, got: %s", string(modelsRaw))
	}

	// Verify API key is passed via env var.
	foundKey := false
	for _, kv := range env {
		if kv == "KIKOBOT_MODEL_KEY=sk-ant-test" {
			foundKey = true
		}
	}
	if !foundKey {
		t.Fatalf("expected KIKOBOT_MODEL_KEY in env")
	}
}

func TestNativeBaseURLNormalization(t *testing.T) {
	cases := []struct {
		model Model
		want  string
	}{
		{
			model: Model{Protocol: "chat_completions", BaseURL: "https://aigw.example.com"},
			want:  "https://aigw.example.com/v1",
		},
		{
			model: Model{Protocol: "chat_completions", BaseURL: "https://aigw.example.com/"},
			want:  "https://aigw.example.com/v1",
		},
		{
			model: Model{Protocol: "chat_completions", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1/"},
			want:  "https://dashscope.aliyuncs.com/compatible-mode/v1",
		},
		{
			model: Model{Protocol: "openai_responses", BaseURL: "https://api.openai.com"},
			want:  "https://api.openai.com/v1",
		},
		{
			model: Model{Protocol: "anthropic_messages", BaseURL: "https://api.anthropic.com/v1/"},
			want:  "https://api.anthropic.com",
		},
	}
	for _, tc := range cases {
		if got := nativeBaseURL(tc.model); got != tc.want {
			t.Fatalf("nativeBaseURL(%+v) = %q, want %q", tc.model, got, tc.want)
		}
	}
}
