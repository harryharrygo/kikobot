package store

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

// DefaultTools is the full set of Pi native local tools enabled for a bot.
var DefaultTools = []string{"read", "bash", "edit", "write", "grep", "find", "ls"}

// NewID generates a URL-safe random identifier with an optional prefix.
func NewID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	if prefix != "" {
		return prefix + "_" + id
	}
	return id
}

func NowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

type ModelProfile struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"` // chat_completions | openai_responses | anthropic_messages
	BaseURL         string `json:"base_url"`
	ModelID         string `json:"model_id"`
	APIKey          string `json:"-"`
	HasAPIKey       bool   `json:"has_api_key"`
	APIKeyPreview   string `json:"api_key_preview"`
	SupportsImages  bool   `json:"supports_images"`
	ContextWindow   int    `json:"context_window"`
	MaxTokens       int    `json:"max_tokens"`
	IsDefault       bool   `json:"is_default"`
	LastTestStatus  string `json:"last_test_status"`
	LastTestMessage string `json:"last_test_message"`
	LastTestedAt    string `json:"last_tested_at"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

type Skill struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SourceType  string `json:"source_type"` // managed | linked
	Path        string `json:"path"`
	IsBuiltin   bool   `json:"is_builtin"`
	Content     string `json:"content,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type MCPServer struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	DisplayName string            `json:"display_name"`
	Description string            `json:"description"`
	Transport   string            `json:"transport"` // stdio | http
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Exposure    string            `json:"exposure"` // direct | codemode | deferred
	TimeoutSec  int               `json:"timeout_sec"`
	Enabled     bool              `json:"enabled"`
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`
}

type Bot struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Role             string   `json:"role"`
	Avatar           string   `json:"avatar"`
	IsDefault        bool     `json:"is_default"`
	SystemPrompt     string   `json:"system_prompt"`
	ModelID          string   `json:"model_id"`
	ThinkingLevel    string   `json:"thinking_level"` // off | minimal | low | medium | high
	WorkDir          string   `json:"work_dir"`
	Tools            []string `json:"tools"`
	SkillIDs         []string `json:"skill_ids"`
	MCPIDs           []string `json:"mcp_ids"`
	ConnectorIDs     []string `json:"connector_ids"`
	DispatchMode     string   `json:"dispatch_mode"` // auto | prefer_agent | self_only
	PreferredAgentID string   `json:"preferred_agent_id"`
	AgentScope       string   `json:"agent_scope"` // all | selected
	AgentIDs         []string `json:"agent_ids"`
	RoutingHints     string   `json:"routing_hints"`
	ConfigVersion    int      `json:"config_version"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
	// Ephemeral runtime fields populated by API responses.
	Busy         bool   `json:"busy,omitempty"`
	PiRunning    bool   `json:"pi_running,omitempty"`
	ActiveTool   string `json:"active_tool,omitempty"`
	PrimaryConv  string `json:"primary_conversation_id,omitempty"`
	LastPreview  string `json:"last_preview,omitempty"`
	LastActiveAt string `json:"last_active_at,omitempty"`
}

// WorkerAgent represents an external local CLI/coding agent connected via ACP (Agent Client Protocol),
// such as Codex, Claude Code, AGY (Antigravity), WorkBuddy (CodeBuddy CLI), or a custom ACP server.
type WorkerAgent struct {
	ID             string            `json:"id"`
	Preset         string            `json:"preset"` // codex | claude-code | agy | workbuddy | custom
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	Capabilities   []string          `json:"capabilities"`
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	Env            map[string]string `json:"-"`
	EnvPreviews    map[string]string `json:"env_previews"`
	PermissionMode string            `json:"permission_mode"` // auto_workspace | auto_all | ask_always
	TimeoutSec     int               `json:"timeout_sec"`
	Enabled        bool              `json:"enabled"`
	Status         string            `json:"status"` // ready | unconfigured | error
	LastError      string            `json:"last_error"`
	LastTestedAt   string            `json:"last_tested_at"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

type AgentRunEvent struct {
	Kind      string `json:"kind"` // tool | plan | status | permission
	ID        string `json:"id,omitempty"`
	Title     string `json:"title"`
	Status    string `json:"status,omitempty"` // running | completed | failed | pending
	Detail    string `json:"detail,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

type AgentRun struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	MessageID      string          `json:"message_id"`
	BotID          string          `json:"bot_id"`
	AgentID        string          `json:"agent_id"`
	AgentName      string          `json:"agent_name"`
	AgentPreset    string          `json:"agent_preset"`
	ACPSessionID   string          `json:"acp_session_id"`
	Cwd            string          `json:"cwd"`
	TaskPrompt     string          `json:"task_prompt"`
	Status         string          `json:"status"` // running | waiting_permission | completed | failed | cancelled
	OutputText     string          `json:"output_text"`
	ThinkingText   string          `json:"thinking_text"`
	Events         []AgentRunEvent `json:"events"`
	ErrorText      string          `json:"error_text"`
	DurationMs     int64           `json:"duration_ms"`
	StartedAt      string          `json:"started_at"`
	FinishedAt     string          `json:"finished_at"`
}

// IMChannel represents an external IM platform bridge (Feishu, DingTalk, WeCom, Telegram)
// bound to a local KikoBot Bot via outbound WebSocket or long-polling (zero public IP needed).
type IMChannel struct {
	ID             string            `json:"id"`
	Platform       string            `json:"platform"` // feishu | dingtalk | wecom | telegram
	Name           string            `json:"name"`
	BotID          string            `json:"bot_id"`
	TriggerMode    string            `json:"trigger_mode"` // mention_in_group | direct_only | all_messages
	Config         map[string]string `json:"config"`
	Secrets        map[string]string `json:"-"`
	SecretPreviews map[string]string `json:"secret_previews"`
	HasSecrets     bool              `json:"has_secrets"`
	Enabled        bool              `json:"enabled"`
	Status         string            `json:"status"` // connected | connecting | disconnected | error
	BotIdentity    string            `json:"bot_identity"`
	LastError      string            `json:"last_error"`
	LastEventAt    string            `json:"last_event_at"`
	MessageCount   int64             `json:"message_count"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

type Connector struct {
	ID             string            `json:"id"`
	Provider       string            `json:"provider"`
	Name           string            `json:"name"`
	AuthMode       string            `json:"auth_mode"`
	Config         map[string]string `json:"config"`
	Secrets        map[string]string `json:"-"`
	SecretPreviews map[string]string `json:"secret_previews"`
	HasSecrets     bool              `json:"has_secrets"`
	AccountLabel   string            `json:"account_label"`
	Status         string            `json:"status"` // connected | pending | error
	LastError      string            `json:"last_error"`
	LastTestedAt   string            `json:"last_tested_at"`
	Enabled        bool              `json:"enabled"`
	BotIDs         []string          `json:"bot_ids,omitempty"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

type OAuthAppConfig struct {
	Provider      string `json:"provider"` // google | github | slack
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"-"`
	HasSecret     bool   `json:"has_secret"`
	SecretPreview string `json:"secret_preview"`
	Configured    bool   `json:"configured"`
	Source        string `json:"source"` // db | env | none
	UpdatedAt     string `json:"updated_at"`
}

type Conversation struct {
	ID                 string   `json:"id"`
	Kind               string   `json:"kind"` // direct | group
	BotID              string   `json:"bot_id"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	WorkDir            string   `json:"work_dir"`
	Pinned             bool     `json:"pinned"`
	MaxRelayHops       int      `json:"max_relay_hops"`
	LastMessagePreview string   `json:"last_message_preview"`
	LastMessageAt      string   `json:"last_message_at"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
	MemberBotIDs       []string `json:"member_bot_ids,omitempty"`
	Members            []Bot    `json:"members,omitempty"`
	EffectiveWorkDir   string   `json:"effective_work_dir,omitempty"`
}

type PiSession struct {
	ID              string `json:"id"`
	ConversationID  string `json:"conversation_id"`
	BotID           string `json:"bot_id"`
	NativeSessionID string `json:"native_session_id"`
	SessionDir      string `json:"session_dir"`
	LastSeenSeq     int64  `json:"last_seen_seq"`
	ConfigVersion   int    `json:"config_version"`
	UpdatedAt       string `json:"updated_at"`
}

type Attachment struct {
	Name    string `json:"name"`
	Path    string `json:"path"` // relative path within effective work_dir
	Size    int64  `json:"size"`
	Mime    string `json:"mime"`
	IsImage bool   `json:"is_image"`
}

type Usage struct {
	Input       int `json:"input,omitempty"`
	Output      int `json:"output,omitempty"`
	CacheRead   int `json:"cacheRead,omitempty"`
	CacheWrite  int `json:"cacheWrite,omitempty"`
	TotalTokens int `json:"totalTokens,omitempty"`
}

type ToolCall struct {
	ID             string `json:"id"`
	MessageID      string `json:"message_id"`
	ConversationID string `json:"conversation_id"`
	BotID          string `json:"bot_id"`
	ToolCallID     string `json:"tool_call_id"`
	ToolName       string `json:"tool_name"`
	SourceKind     string `json:"source_kind"` // builtin | mcp
	SourceName     string `json:"source_name"`
	Args           any    `json:"args"`
	ResultText     string `json:"result_text"`
	Status         string `json:"status"` // running | completed | failed
	IsError        bool   `json:"is_error"`
	DurationMs     int64  `json:"duration_ms"`
	StartedAt      string `json:"started_at"`
	FinishedAt     string `json:"finished_at"`
}

type Message struct {
	Seq            int64        `json:"seq"`
	ID             string       `json:"id"`
	ConversationID string       `json:"conversation_id"`
	Role           string       `json:"role"` // user | assistant | system
	SenderBotID    string       `json:"sender_bot_id"`
	SenderName     string       `json:"sender_name"`
	SenderAvatar   string       `json:"sender_avatar,omitempty"`
	Content        string       `json:"content"`
	Thinking       string       `json:"thinking"`
	Attachments    []Attachment `json:"attachments"`
	Mentions       []string     `json:"mentions"`
	Status         string       `json:"status"` // streaming | completed | interrupted | failed
	ErrorText      string       `json:"error_text"`
	Usage          *Usage       `json:"usage,omitempty"`
	ToolCalls      []ToolCall   `json:"tool_calls"`
	CreatedAt      string       `json:"created_at"`
	UpdatedAt      string       `json:"updated_at"`
}
