package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrConflict  = errors.New("conflict")
	ErrInvalid   = errors.New("invalid input")
)

type Store struct {
	db            *sql.DB
	dataDir       string
	workspacesDir string
	groupsDir     string
	sessionsDir   string
	skillsDir     string
}

func Open(dbPath, dataDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{
		db:            db,
		dataDir:       dataDir,
		workspacesDir: filepath.Join(dataDir, "workspaces"),
		groupsDir:     filepath.Join(dataDir, "groups"),
		sessionsDir:   filepath.Join(dataDir, "sessions"),
		skillsDir:     filepath.Join(dataDir, "skills"),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	if err := s.seedDefaults(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("seed defaults: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS models (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	base_url TEXT NOT NULL,
	model_id TEXT NOT NULL,
	api_key TEXT NOT NULL DEFAULT '',
	supports_images INTEGER NOT NULL DEFAULT 0,
	context_window INTEGER NOT NULL DEFAULT 128000,
	max_tokens INTEGER NOT NULL DEFAULT 16384,
	is_default INTEGER NOT NULL DEFAULT 0,
	last_test_status TEXT NOT NULL DEFAULT '',
	last_test_message TEXT NOT NULL DEFAULT '',
	last_tested_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS skills (
	id TEXT PRIMARY KEY,
	slug TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	description TEXT NOT NULL,
	source_type TEXT NOT NULL DEFAULT 'managed',
	path TEXT NOT NULL,
	is_builtin INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mcp_servers (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	transport TEXT NOT NULL,
	command TEXT NOT NULL DEFAULT '',
	args_json TEXT NOT NULL DEFAULT '[]',
	env_json TEXT NOT NULL DEFAULT '{}',
	url TEXT NOT NULL DEFAULT '',
	headers_json TEXT NOT NULL DEFAULT '{}',
	exposure TEXT NOT NULL DEFAULT 'direct',
	timeout_sec INTEGER NOT NULL DEFAULT 60,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS bots (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT '',
	avatar TEXT NOT NULL DEFAULT 'kiko',
	is_default INTEGER NOT NULL DEFAULT 0,
	system_prompt TEXT NOT NULL DEFAULT '',
	model_id TEXT NOT NULL DEFAULT '',
	thinking_level TEXT NOT NULL DEFAULT 'off',
	work_dir TEXT NOT NULL,
	tools_json TEXT NOT NULL DEFAULT '["read","bash","edit","write","grep","find","ls"]',
	skill_ids_json TEXT NOT NULL DEFAULT '[]',
	mcp_ids_json TEXT NOT NULL DEFAULT '[]',
	config_version INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS conversations (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	bot_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	work_dir TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	max_relay_hops INTEGER NOT NULL DEFAULT 3,
	last_message_preview TEXT NOT NULL DEFAULT '',
	last_message_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_conversations_bot_id ON conversations(bot_id);
CREATE INDEX IF NOT EXISTS idx_conversations_last_msg ON conversations(last_message_at DESC);

CREATE TABLE IF NOT EXISTS conversation_members (
	conversation_id TEXT NOT NULL,
	bot_id TEXT NOT NULL,
	position INTEGER NOT NULL DEFAULT 0,
	joined_at TEXT NOT NULL,
	PRIMARY KEY (conversation_id, bot_id),
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
	FOREIGN KEY (bot_id) REFERENCES bots(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS pi_sessions (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL,
	bot_id TEXT NOT NULL,
	native_session_id TEXT NOT NULL DEFAULT '',
	session_dir TEXT NOT NULL,
	last_seen_seq INTEGER NOT NULL DEFAULT 0,
	config_version INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	UNIQUE(conversation_id, bot_id),
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
	FOREIGN KEY (bot_id) REFERENCES bots(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS messages (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	id TEXT NOT NULL UNIQUE,
	conversation_id TEXT NOT NULL,
	role TEXT NOT NULL,
	sender_bot_id TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	thinking TEXT NOT NULL DEFAULT '',
	attachments_json TEXT NOT NULL DEFAULT '[]',
	mentions_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'completed',
	error_text TEXT NOT NULL DEFAULT '',
	usage_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_messages_conv_seq ON messages(conversation_id, seq);

CREATE TABLE IF NOT EXISTS tool_calls (
	id TEXT PRIMARY KEY,
	message_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL,
	bot_id TEXT NOT NULL,
	tool_call_id TEXT NOT NULL,
	tool_name TEXT NOT NULL,
	source_kind TEXT NOT NULL DEFAULT 'builtin',
	source_name TEXT NOT NULL DEFAULT '',
	args_json TEXT NOT NULL DEFAULT '{}',
	result_text TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'running',
	is_error INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE,
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_tool_calls_msg ON tool_calls(message_id);
CREATE INDEX IF NOT EXISTS idx_tool_calls_conv ON tool_calls(conversation_id);

CREATE TABLE IF NOT EXISTS connectors (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	name TEXT NOT NULL,
	auth_mode TEXT NOT NULL DEFAULT '',
	config_json TEXT NOT NULL DEFAULT '{}',
	secrets_json TEXT NOT NULL DEFAULT '{}',
	account_label TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	last_error TEXT NOT NULL DEFAULT '',
	last_tested_at TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS oauth_apps (
	provider TEXT PRIMARY KEY,
	client_id TEXT NOT NULL DEFAULT '',
	client_secret TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS worker_agents (
	id TEXT PRIMARY KEY,
	preset TEXT NOT NULL DEFAULT 'custom',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	capabilities_json TEXT NOT NULL DEFAULT '[]',
	command TEXT NOT NULL DEFAULT '',
	args_json TEXT NOT NULL DEFAULT '[]',
	env_json TEXT NOT NULL DEFAULT '{}',
	permission_mode TEXT NOT NULL DEFAULT 'auto_workspace',
	timeout_sec INTEGER NOT NULL DEFAULT 600,
	enabled INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'unconfigured',
	last_error TEXT NOT NULL DEFAULT '',
	last_tested_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_runs (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL,
	message_id TEXT NOT NULL DEFAULT '',
	bot_id TEXT NOT NULL,
	agent_id TEXT NOT NULL,
	agent_name TEXT NOT NULL DEFAULT '',
	agent_preset TEXT NOT NULL DEFAULT 'custom',
	acp_session_id TEXT NOT NULL DEFAULT '',
	cwd TEXT NOT NULL DEFAULT '',
	task_prompt TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'running',
	output_text TEXT NOT NULL DEFAULT '',
	thinking_text TEXT NOT NULL DEFAULT '',
	events_json TEXT NOT NULL DEFAULT '[]',
	error_text TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_agent_runs_conv ON agent_runs(conversation_id, started_at);
CREATE INDEX IF NOT EXISTS idx_agent_runs_msg ON agent_runs(message_id);

CREATE TABLE IF NOT EXISTS im_channels (
	id TEXT PRIMARY KEY,
	platform TEXT NOT NULL,
	name TEXT NOT NULL,
	bot_id TEXT NOT NULL,
	trigger_mode TEXT NOT NULL DEFAULT 'mention_in_group',
	config_json TEXT NOT NULL DEFAULT '{}',
	secrets_json TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'disconnected',
	bot_identity TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	last_event_at TEXT NOT NULL DEFAULT '',
	message_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS im_chat_bindings (
	channel_id TEXT NOT NULL,
	external_chat_id TEXT NOT NULL,
	chat_type TEXT NOT NULL DEFAULT 'direct',
	chat_title TEXT NOT NULL DEFAULT '',
	conversation_id TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (channel_id, external_chat_id),
	FOREIGN KEY (channel_id) REFERENCES im_channels(id) ON DELETE CASCADE,
	FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	// Idempotent column migrations for existing databases.
	botAlterStmts := []string{
		`ALTER TABLE bots ADD COLUMN connector_ids_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE bots ADD COLUMN dispatch_mode TEXT NOT NULL DEFAULT 'auto'`,
		`ALTER TABLE bots ADD COLUMN preferred_agent_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE bots ADD COLUMN agent_scope TEXT NOT NULL DEFAULT 'all'`,
		`ALTER TABLE bots ADD COLUMN agent_ids_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE bots ADD COLUMN routing_hints TEXT NOT NULL DEFAULT ''`,
	}
	for _, stmt := range botAlterStmts {
		if _, err := s.db.Exec(stmt); err != nil {
			if !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
				return err
			}
		}
	}
	// Mark any leftover streaming messages or active agent runs from a prior unclean exit as interrupted/cancelled.
	if _, err := s.db.Exec(`UPDATE messages SET status = 'interrupted', error_text = CASE WHEN error_text = '' THEN '服务重启，本轮输出已中断' ELSE error_text END WHERE status = 'streaming'`); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE agent_runs SET status = 'cancelled', error_text = CASE WHEN error_text = '' THEN '服务重启，委派任务已中断' ELSE error_text END WHERE status IN ('running', 'waiting_permission')`)
	return err
}

// ---------- Models ----------

func (s *Store) ListModels() ([]ModelProfile, error) {
	rows, err := s.db.Query(`SELECT id, name, protocol, base_url, model_id, api_key, supports_images, context_window, max_tokens, is_default, last_test_status, last_test_message, last_tested_at, created_at, updated_at FROM models ORDER BY is_default DESC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModelProfile{}
	for rows.Next() {
		m, scanErr := scanModel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetModel(id string) (ModelProfile, error) {
	row := s.db.QueryRow(`SELECT id, name, protocol, base_url, model_id, api_key, supports_images, context_window, max_tokens, is_default, last_test_status, last_test_message, last_tested_at, created_at, updated_at FROM models WHERE id = ?`, id)
	m, err := scanModel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ModelProfile{}, ErrNotFound
	}
	return m, err
}

func (s *Store) GetDefaultModel() (ModelProfile, error) {
	row := s.db.QueryRow(`SELECT id, name, protocol, base_url, model_id, api_key, supports_images, context_window, max_tokens, is_default, last_test_status, last_test_message, last_tested_at, created_at, updated_at FROM models ORDER BY is_default DESC, created_at ASC LIMIT 1`)
	m, err := scanModel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ModelProfile{}, ErrNotFound
	}
	return m, err
}

func (s *Store) ResolveModelForBot(bot Bot) (ModelProfile, error) {
	if strings.TrimSpace(bot.ModelID) != "" {
		m, err := s.GetModel(bot.ModelID)
		if err == nil {
			return m, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return ModelProfile{}, err
		}
	}
	return s.GetDefaultModel()
}

type ModelInput struct {
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	BaseURL        string `json:"base_url"`
	ModelID        string `json:"model_id"`
	APIKey         string `json:"api_key"`
	ClearAPIKey    bool   `json:"clear_api_key"`
	SupportsImages bool   `json:"supports_images"`
	ContextWindow  int    `json:"context_window"`
	MaxTokens      int    `json:"max_tokens"`
	IsDefault      bool   `json:"is_default"`
}

func validateModelInput(in *ModelInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Protocol = strings.TrimSpace(in.Protocol)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.ModelID = strings.TrimSpace(in.ModelID)
	in.APIKey = strings.TrimSpace(in.APIKey)
	if in.Name == "" {
		in.Name = in.ModelID
	}
	if in.Name == "" || in.BaseURL == "" || in.ModelID == "" {
		return fmt.Errorf("%w: 模型名称、API 地址与 Model ID 不能为空", ErrInvalid)
	}
	switch in.Protocol {
	case "chat_completions", "openai_responses", "anthropic_messages":
	default:
		return fmt.Errorf("%w: 不支持的模型协议 %q", ErrInvalid, in.Protocol)
	}
	if in.ContextWindow <= 0 {
		in.ContextWindow = 128000
	}
	if in.MaxTokens <= 0 {
		in.MaxTokens = 16384
	}
	return nil
}

func (s *Store) CreateModel(in ModelInput) (ModelProfile, error) {
	if err := validateModelInput(&in); err != nil {
		return ModelProfile{}, err
	}
	var count int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM models`).Scan(&count)
	if count == 0 {
		in.IsDefault = true
	}

	now := NowRFC3339()
	id := NewID("mdl")
	tx, err := s.db.Begin()
	if err != nil {
		return ModelProfile{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if in.IsDefault {
		if _, err = tx.Exec(`UPDATE models SET is_default = 0`); err != nil {
			return ModelProfile{}, err
		}
	}
	_, err = tx.Exec(`INSERT INTO models (id, name, protocol, base_url, model_id, api_key, supports_images, context_window, max_tokens, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Name, in.Protocol, in.BaseURL, in.ModelID, in.APIKey, boolInt(in.SupportsImages), in.ContextWindow, in.MaxTokens, boolInt(in.IsDefault), now, now)
	if err != nil {
		return ModelProfile{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModelProfile{}, err
	}
	return s.GetModel(id)
}

func (s *Store) UpdateModel(id string, in ModelInput) (ModelProfile, error) {
	existing, err := s.GetModel(id)
	if err != nil {
		return ModelProfile{}, err
	}
	if err := validateModelInput(&in); err != nil {
		return ModelProfile{}, err
	}
	apiKey := existing.APIKey
	if in.ClearAPIKey {
		apiKey = ""
	} else if in.APIKey != "" {
		apiKey = in.APIKey
	}

	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return ModelProfile{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if in.IsDefault {
		if _, err = tx.Exec(`UPDATE models SET is_default = 0`); err != nil {
			return ModelProfile{}, err
		}
	}
	_, err = tx.Exec(`UPDATE models SET name=?, protocol=?, base_url=?, model_id=?, api_key=?, supports_images=?, context_window=?, max_tokens=?, is_default=?, updated_at=? WHERE id=?`,
		in.Name, in.Protocol, in.BaseURL, in.ModelID, apiKey, boolInt(in.SupportsImages), in.ContextWindow, in.MaxTokens, boolInt(in.IsDefault), now, id)
	if err != nil {
		return ModelProfile{}, err
	}
	// Bump config_version on bots referencing this model (or using default model).
	_, _ = tx.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ? WHERE model_id = ? OR model_id = ''`, now, id)
	if err := tx.Commit(); err != nil {
		return ModelProfile{}, err
	}
	return s.GetModel(id)
}

func (s *Store) SetDefaultModel(id string) (ModelProfile, error) {
	if _, err := s.GetModel(id); err != nil {
		return ModelProfile{}, err
	}
	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return ModelProfile{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`UPDATE models SET is_default = 0`); err != nil {
		return ModelProfile{}, err
	}
	if _, err = tx.Exec(`UPDATE models SET is_default = 1, updated_at = ? WHERE id = ?`, now, id); err != nil {
		return ModelProfile{}, err
	}
	_, _ = tx.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ? WHERE model_id = ''`, now)
	if err := tx.Commit(); err != nil {
		return ModelProfile{}, err
	}
	return s.GetModel(id)
}

func (s *Store) RecordModelTest(id, status, message string) error {
	now := NowRFC3339()
	_, err := s.db.Exec(`UPDATE models SET last_test_status = ?, last_test_message = ?, last_tested_at = ?, updated_at = ? WHERE id = ?`, status, message, now, now, id)
	return err
}

func (s *Store) DeleteModel(id string) error {
	existing, err := s.GetModel(id)
	if err != nil {
		return err
	}
	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`DELETE FROM models WHERE id = ?`, id); err != nil {
		return err
	}
	_, _ = tx.Exec(`UPDATE bots SET model_id = '', config_version = config_version + 1, updated_at = ? WHERE model_id = ?`, now, id)
	if existing.IsDefault {
		_, _ = tx.Exec(`UPDATE models SET is_default = 1 WHERE id = (SELECT id FROM models ORDER BY created_at ASC LIMIT 1)`)
	}
	return tx.Commit()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanModel(r rowScanner) (ModelProfile, error) {
	var m ModelProfile
	var supportsImages, isDefault int
	err := r.Scan(&m.ID, &m.Name, &m.Protocol, &m.BaseURL, &m.ModelID, &m.APIKey, &supportsImages, &m.ContextWindow, &m.MaxTokens, &isDefault, &m.LastTestStatus, &m.LastTestMessage, &m.LastTestedAt, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return ModelProfile{}, err
	}
	m.SupportsImages = supportsImages != 0
	m.IsDefault = isDefault != 0
	m.HasAPIKey = strings.TrimSpace(m.APIKey) != ""
	m.APIKeyPreview = MaskSecret(m.APIKey)
	return m, nil
}

// ---------- Skills ----------

var slugRegex = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type SkillInput struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SourceType  string `json:"source_type"` // managed | linked
	Path        string `json:"path"`
	Content     string `json:"content"`
}

func (s *Store) ListSkills() ([]Skill, error) {
	rows, err := s.db.Query(`SELECT id, slug, name, description, source_type, path, is_builtin, created_at, updated_at FROM skills ORDER BY is_builtin DESC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Skill{}
	for rows.Next() {
		var sk Skill
		var builtin int
		if err := rows.Scan(&sk.ID, &sk.Slug, &sk.Name, &sk.Description, &sk.SourceType, &sk.Path, &builtin, &sk.CreatedAt, &sk.UpdatedAt); err != nil {
			return nil, err
		}
		sk.IsBuiltin = builtin != 0
		out = append(out, sk)
	}
	return out, rows.Err()
}

func (s *Store) GetSkill(id string) (Skill, error) {
	var sk Skill
	var builtin int
	err := s.db.QueryRow(`SELECT id, slug, name, description, source_type, path, is_builtin, created_at, updated_at FROM skills WHERE id = ?`, id).
		Scan(&sk.ID, &sk.Slug, &sk.Name, &sk.Description, &sk.SourceType, &sk.Path, &builtin, &sk.CreatedAt, &sk.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	if err != nil {
		return Skill{}, err
	}
	sk.IsBuiltin = builtin != 0
	if raw, readErr := os.ReadFile(filepath.Join(sk.Path, "SKILL.md")); readErr == nil {
		sk.Content = string(raw)
	}
	return sk, nil
}

func (s *Store) GetSkillsByIDs(ids []string) ([]Skill, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.ListSkills()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Skill, len(all))
	for _, sk := range all {
		byID[sk.ID] = sk
	}
	out := make([]Skill, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if sk, ok := byID[id]; ok {
			seen[id] = true
			out = append(out, sk)
		}
	}
	return out, nil
}

func normalizeSkillContent(slug, description, content string) string {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "---\n") {
		return trimmed + "\n"
	}
	desc := strings.ReplaceAll(strings.TrimSpace(description), "\n", " ")
	if desc == "" {
		desc = "Custom KikoBot skill"
	}
	body := trimmed
	if body == "" {
		body = "# " + slug + "\n\n请按以下工作方法完成任务。\n"
	}
	return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", slug, desc, body)
}

func (s *Store) CreateSkill(in SkillInput) (Skill, error) {
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.SourceType = strings.TrimSpace(in.SourceType)
	if in.SourceType == "" {
		in.SourceType = "managed"
	}
	if !slugRegex.MatchString(in.Slug) || len(in.Slug) > 64 {
		return Skill{}, fmt.Errorf("%w: Skill 标识只允许小写字母、数字和连字符（如 code-review）", ErrInvalid)
	}
	if in.Name == "" {
		in.Name = in.Slug
	}
	if in.Description == "" {
		return Skill{}, fmt.Errorf("%w: Skill 描述不能为空（用于让 Pi 决定何时触发）", ErrInvalid)
	}

	var targetDir string
	switch in.SourceType {
	case "managed":
		targetDir = filepath.Join(s.skillsDir, in.Slug)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return Skill{}, err
		}
		content := normalizeSkillContent(in.Slug, in.Description, in.Content)
		if err := os.WriteFile(filepath.Join(targetDir, "SKILL.md"), []byte(content), 0o644); err != nil {
			return Skill{}, err
		}
	case "linked":
		abs, err := filepath.Abs(strings.TrimSpace(in.Path))
		if err != nil {
			return Skill{}, fmt.Errorf("%w: 无效的本地路径", ErrInvalid)
		}
		if _, err := os.Stat(filepath.Join(abs, "SKILL.md")); err != nil {
			return Skill{}, fmt.Errorf("%w: 指定目录下未找到 SKILL.md", ErrInvalid)
		}
		targetDir = abs
	default:
		return Skill{}, fmt.Errorf("%w: 不支持的 Skill 来源类型", ErrInvalid)
	}

	now := NowRFC3339()
	id := NewID("skl")
	_, err := s.db.Exec(`INSERT INTO skills (id, slug, name, description, source_type, path, is_builtin, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		id, in.Slug, in.Name, in.Description, in.SourceType, targetDir, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Skill{}, fmt.Errorf("%w: Skill 标识 %q 已存在", ErrConflict, in.Slug)
		}
		return Skill{}, err
	}
	return s.GetSkill(id)
}

func (s *Store) UpdateSkill(id string, in SkillInput) (Skill, error) {
	existing, err := s.GetSkill(id)
	if err != nil {
		return Skill{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		desc = existing.Description
	}
	if existing.SourceType == "managed" && strings.TrimSpace(in.Content) != "" {
		content := normalizeSkillContent(existing.Slug, desc, in.Content)
		if err := os.WriteFile(filepath.Join(existing.Path, "SKILL.md"), []byte(content), 0o644); err != nil {
			return Skill{}, err
		}
	}
	now := NowRFC3339()
	if _, err := s.db.Exec(`UPDATE skills SET name = ?, description = ?, updated_at = ? WHERE id = ?`, name, desc, now, id); err != nil {
		return Skill{}, err
	}
	_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
	return s.GetSkill(id)
}

func (s *Store) DeleteSkill(id string) error {
	existing, err := s.GetSkill(id)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM skills WHERE id = ?`, id); err != nil {
		return err
	}
	if existing.SourceType == "managed" && strings.HasPrefix(existing.Path, s.skillsDir+string(os.PathSeparator)) {
		_ = os.RemoveAll(existing.Path)
	}
	// Detach from bots.
	bots, _ := s.ListBots()
	now := NowRFC3339()
	for _, b := range bots {
		filtered := make([]string, 0, len(b.SkillIDs))
		changed := false
		for _, sid := range b.SkillIDs {
			if sid == id {
				changed = true
				continue
			}
			filtered = append(filtered, sid)
		}
		if changed {
			raw, _ := json.Marshal(filtered)
			_, _ = s.db.Exec(`UPDATE bots SET skill_ids_json = ?, config_version = config_version + 1, updated_at = ? WHERE id = ?`, string(raw), now, b.ID)
		}
	}
	return nil
}

// ---------- MCP Servers ----------

var mcpNameRegex = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type MCPServerInput struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"display_name"`
	Description string            `json:"description"`
	Transport   string            `json:"transport"` // stdio | http
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Exposure    string            `json:"exposure"`
	TimeoutSec  int               `json:"timeout_sec"`
	Enabled     *bool             `json:"enabled"`
}

func validateMCPInput(in *MCPServerInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.Description = strings.TrimSpace(in.Description)
	in.Transport = strings.TrimSpace(in.Transport)
	in.Command = strings.TrimSpace(in.Command)
	in.URL = strings.TrimSpace(in.URL)
	if !mcpNameRegex.MatchString(in.Name) {
		return fmt.Errorf("%w: MCP 标识只允许字母、数字、下划线和连字符", ErrInvalid)
	}
	if in.DisplayName == "" {
		in.DisplayName = in.Name
	}
	switch in.Transport {
	case "stdio":
		if in.Command == "" {
			return fmt.Errorf("%w: stdio 类型 MCP 必须填写启动命令 (command)", ErrInvalid)
		}
	case "http":
		if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
			return fmt.Errorf("%w: http 类型 MCP 必须填写合法的 http(s):// URL", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: MCP transport 只支持 stdio 或 http", ErrInvalid)
	}
	switch in.Exposure {
	case "", "direct", "codemode", "deferred":
		if in.Exposure == "" {
			in.Exposure = "direct"
		}
	default:
		return fmt.Errorf("%w: 不支持的 exposure 模式 %q", ErrInvalid, in.Exposure)
	}
	if in.TimeoutSec <= 0 {
		in.TimeoutSec = 60
	}
	if in.Args == nil {
		in.Args = []string{}
	}
	if in.Env == nil {
		in.Env = map[string]string{}
	}
	if in.Headers == nil {
		in.Headers = map[string]string{}
	}
	return nil
}

func (s *Store) ListMCPServers() ([]MCPServer, error) {
	rows, err := s.db.Query(`SELECT id, name, display_name, description, transport, command, args_json, env_json, url, headers_json, exposure, timeout_sec, enabled, created_at, updated_at FROM mcp_servers ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPServer{}
	for rows.Next() {
		m, scanErr := scanMCP(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetMCPServer(id string) (MCPServer, error) {
	row := s.db.QueryRow(`SELECT id, name, display_name, description, transport, command, args_json, env_json, url, headers_json, exposure, timeout_sec, enabled, created_at, updated_at FROM mcp_servers WHERE id = ?`, id)
	m, err := scanMCP(row)
	if errors.Is(err, sql.ErrNoRows) {
		return MCPServer{}, ErrNotFound
	}
	return m, err
}

func (s *Store) GetMCPServersByIDs(ids []string) ([]MCPServer, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.ListMCPServers()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]MCPServer, len(all))
	for _, srv := range all {
		byID[srv.ID] = srv
	}
	out := make([]MCPServer, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if srv, ok := byID[id]; ok && srv.Enabled {
			seen[id] = true
			out = append(out, srv)
		}
	}
	return out, nil
}

func (s *Store) CreateMCPServer(in MCPServerInput) (MCPServer, error) {
	if err := validateMCPInput(&in); err != nil {
		return MCPServer{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	argsJSON, _ := json.Marshal(in.Args)
	envJSON, _ := json.Marshal(in.Env)
	headersJSON, _ := json.Marshal(in.Headers)
	now := NowRFC3339()
	id := NewID("mcp")
	_, err := s.db.Exec(`INSERT INTO mcp_servers (id, name, display_name, description, transport, command, args_json, env_json, url, headers_json, exposure, timeout_sec, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Name, in.DisplayName, in.Description, in.Transport, in.Command, string(argsJSON), string(envJSON), in.URL, string(headersJSON), in.Exposure, in.TimeoutSec, boolInt(enabled), now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return MCPServer{}, fmt.Errorf("%w: MCP 名称 %q 已存在", ErrConflict, in.Name)
		}
		return MCPServer{}, err
	}
	return s.GetMCPServer(id)
}

func (s *Store) UpdateMCPServer(id string, in MCPServerInput) (MCPServer, error) {
	existing, err := s.GetMCPServer(id)
	if err != nil {
		return MCPServer{}, err
	}
	if err := validateMCPInput(&in); err != nil {
		return MCPServer{}, err
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	argsJSON, _ := json.Marshal(in.Args)
	envJSON, _ := json.Marshal(in.Env)
	headersJSON, _ := json.Marshal(in.Headers)
	now := NowRFC3339()
	_, err = s.db.Exec(`UPDATE mcp_servers SET name=?, display_name=?, description=?, transport=?, command=?, args_json=?, env_json=?, url=?, headers_json=?, exposure=?, timeout_sec=?, enabled=?, updated_at=? WHERE id=?`,
		in.Name, in.DisplayName, in.Description, in.Transport, in.Command, string(argsJSON), string(envJSON), in.URL, string(headersJSON), in.Exposure, in.TimeoutSec, boolInt(enabled), now, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return MCPServer{}, fmt.Errorf("%w: MCP 名称 %q 已存在", ErrConflict, in.Name)
		}
		return MCPServer{}, err
	}
	_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
	return s.GetMCPServer(id)
}

func (s *Store) DeleteMCPServer(id string) error {
	if _, err := s.GetMCPServer(id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM mcp_servers WHERE id = ?`, id); err != nil {
		return err
	}
	bots, _ := s.ListBots()
	now := NowRFC3339()
	for _, b := range bots {
		filtered := make([]string, 0, len(b.MCPIDs))
		changed := false
		for _, mid := range b.MCPIDs {
			if mid == id {
				changed = true
				continue
			}
			filtered = append(filtered, mid)
		}
		if changed {
			raw, _ := json.Marshal(filtered)
			_, _ = s.db.Exec(`UPDATE bots SET mcp_ids_json = ?, config_version = config_version + 1, updated_at = ? WHERE id = ?`, string(raw), now, b.ID)
		}
	}
	return nil
}

func scanMCP(r rowScanner) (MCPServer, error) {
	var m MCPServer
	var argsJSON, envJSON, headersJSON string
	var enabled int
	err := r.Scan(&m.ID, &m.Name, &m.DisplayName, &m.Description, &m.Transport, &m.Command, &argsJSON, &envJSON, &m.URL, &headersJSON, &m.Exposure, &m.TimeoutSec, &enabled, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return MCPServer{}, err
	}
	m.Enabled = enabled != 0
	m.Args = []string{}
	m.Env = map[string]string{}
	m.Headers = map[string]string{}
	_ = json.Unmarshal([]byte(argsJSON), &m.Args)
	_ = json.Unmarshal([]byte(envJSON), &m.Env)
	_ = json.Unmarshal([]byte(headersJSON), &m.Headers)
	return m, nil
}

// ---------- Bots ----------

type BotInput struct {
	Name             string   `json:"name"`
	Role             string   `json:"role"`
	Avatar           string   `json:"avatar"`
	SystemPrompt     string   `json:"system_prompt"`
	ModelID          string   `json:"model_id"`
	ThinkingLevel    string   `json:"thinking_level"`
	WorkDir          string   `json:"work_dir"`
	Tools            []string `json:"tools"`
	SkillIDs         []string `json:"skill_ids"`
	MCPIDs           []string `json:"mcp_ids"`
	ConnectorIDs     []string `json:"connector_ids"`
	DispatchMode     string   `json:"dispatch_mode"`
	PreferredAgentID string   `json:"preferred_agent_id"`
	AgentScope       string   `json:"agent_scope"`
	AgentIDs         []string `json:"agent_ids"`
	RoutingHints     string   `json:"routing_hints"`
}

func normalizeDispatchMode(mode string) string {
	switch strings.TrimSpace(mode) {
	case "auto", "prefer_agent", "self_only":
		return strings.TrimSpace(mode)
	default:
		return "auto"
	}
}

func normalizeAgentScope(scope string) string {
	switch strings.TrimSpace(scope) {
	case "all", "selected":
		return strings.TrimSpace(scope)
	default:
		return "all"
	}
}

func normalizeTools(tools []string) []string {
	if tools == nil {
		return append([]string(nil), DefaultTools...)
	}
	allowed := map[string]bool{"read": true, "bash": true, "edit": true, "write": true, "grep": true, "find": true, "ls": true}
	out := make([]string, 0, len(tools))
	seen := map[string]bool{}
	for _, t := range tools {
		t = strings.TrimSpace(t)
		if allowed[t] && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func normalizeThinking(level string) string {
	switch strings.TrimSpace(level) {
	case "off", "minimal", "low", "medium", "high":
		return strings.TrimSpace(level)
	default:
		return "off"
	}
}

const botSelectCols = `id, name, role, avatar, is_default, system_prompt, model_id, thinking_level, work_dir, tools_json, skill_ids_json, mcp_ids_json, connector_ids_json, dispatch_mode, preferred_agent_id, agent_scope, agent_ids_json, routing_hints, config_version, created_at, updated_at`

func (s *Store) ListBots() ([]Bot, error) {
	rows, err := s.db.Query(`SELECT ` + botSelectCols + ` FROM bots ORDER BY is_default DESC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	out := []Bot{}
	for rows.Next() {
		b, scanErr := scanBot(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		out = append(out, b)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}
	// Populate primary conversation and preview for IM sidebar.
	for i := range out {
		var convID, preview, lastAt string
		err := s.db.QueryRow(`SELECT id, last_message_preview, last_message_at FROM conversations WHERE kind = 'direct' AND bot_id = ? ORDER BY last_message_at DESC, created_at DESC LIMIT 1`, out[i].ID).
			Scan(&convID, &preview, &lastAt)
		if err == nil {
			out[i].PrimaryConv = convID
			out[i].LastPreview = preview
			out[i].LastActiveAt = lastAt
		}
	}
	return out, nil
}

func (s *Store) GetBot(id string) (Bot, error) {
	row := s.db.QueryRow(`SELECT `+botSelectCols+` FROM bots WHERE id = ?`, id)
	b, err := scanBot(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Bot{}, ErrNotFound
	}
	if err != nil {
		return Bot{}, err
	}
	_ = s.db.QueryRow(`SELECT id, last_message_preview, last_message_at FROM conversations WHERE kind = 'direct' AND bot_id = ? ORDER BY last_message_at DESC, created_at DESC LIMIT 1`, b.ID).
		Scan(&b.PrimaryConv, &b.LastPreview, &b.LastActiveAt)
	return b, nil
}

func (s *Store) CreateBot(in BotInput) (Bot, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Bot{}, fmt.Errorf("%w: 机器人名称不能为空", ErrInvalid)
	}
	id := NewID("bot")
	avatar := strings.TrimSpace(in.Avatar)
	if avatar == "" {
		avatar = "cn-v2-01"
	}
	workDir := strings.TrimSpace(in.WorkDir)
	if workDir == "" {
		workDir = filepath.Join(s.workspacesDir, id)
	} else {
		workDir = expandUserHome(workDir)
		abs, err := filepath.Abs(workDir)
		if err != nil {
			return Bot{}, fmt.Errorf("%w: 无效的工作目录", ErrInvalid)
		}
		workDir = abs
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return Bot{}, fmt.Errorf("create bot work_dir: %w", err)
	}

	tools := normalizeTools(in.Tools)
	skills := nonNilStrings(in.SkillIDs)
	mcps := nonNilStrings(in.MCPIDs)
	conns := nonNilStrings(in.ConnectorIDs)
	dispatchMode := normalizeDispatchMode(in.DispatchMode)
	agentScope := normalizeAgentScope(in.AgentScope)
	agentIDs := nonNilStrings(dedupeStrings(in.AgentIDs))
	toolsJSON, _ := json.Marshal(tools)
	skillsJSON, _ := json.Marshal(skills)
	mcpsJSON, _ := json.Marshal(mcps)
	connsJSON, _ := json.Marshal(conns)
	agentsJSON, _ := json.Marshal(agentIDs)
	now := NowRFC3339()

	tx, err := s.db.Begin()
	if err != nil {
		return Bot{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`INSERT INTO bots (id, name, role, avatar, is_default, system_prompt, model_id, thinking_level, work_dir, tools_json, skill_ids_json, mcp_ids_json, connector_ids_json, dispatch_mode, preferred_agent_id, agent_scope, agent_ids_json, routing_hints, config_version, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		id, in.Name, strings.TrimSpace(in.Role), avatar, strings.TrimSpace(in.SystemPrompt), strings.TrimSpace(in.ModelID), normalizeThinking(in.ThinkingLevel), workDir, string(toolsJSON), string(skillsJSON), string(mcpsJSON), string(connsJSON), dispatchMode, strings.TrimSpace(in.PreferredAgentID), agentScope, string(agentsJSON), strings.TrimSpace(in.RoutingHints), now, now)
	if err != nil {
		return Bot{}, err
	}
	convID := NewID("conv")
	_, err = tx.Exec(`INSERT INTO conversations (id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at) VALUES (?, 'direct', ?, '主对话', '', '', 1, 0, '', ?, ?, ?)`,
		convID, id, now, now, now)
	if err != nil {
		return Bot{}, err
	}
	if err := tx.Commit(); err != nil {
		return Bot{}, err
	}
	return s.GetBot(id)
}

func (s *Store) UpdateBot(id string, in BotInput) (Bot, error) {
	existing, err := s.GetBot(id)
	if err != nil {
		return Bot{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Bot{}, fmt.Errorf("%w: 机器人名称不能为空", ErrInvalid)
	}
	avatar := strings.TrimSpace(in.Avatar)
	if avatar == "" {
		avatar = existing.Avatar
	}
	workDir := strings.TrimSpace(in.WorkDir)
	if workDir == "" {
		workDir = existing.WorkDir
	} else {
		workDir = expandUserHome(workDir)
		abs, absErr := filepath.Abs(workDir)
		if absErr != nil {
			return Bot{}, fmt.Errorf("%w: 无效的工作目录", ErrInvalid)
		}
		workDir = abs
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return Bot{}, fmt.Errorf("prepare work_dir: %w", err)
	}

	tools := normalizeTools(in.Tools)
	skills := nonNilStrings(in.SkillIDs)
	mcps := nonNilStrings(in.MCPIDs)
	conns := existing.ConnectorIDs
	if in.ConnectorIDs != nil {
		conns = dedupeStrings(in.ConnectorIDs)
	}
	dispatchMode := existing.DispatchMode
	if strings.TrimSpace(in.DispatchMode) != "" {
		dispatchMode = normalizeDispatchMode(in.DispatchMode)
	}
	if dispatchMode == "" {
		dispatchMode = "auto"
	}
	preferredAgentID := existing.PreferredAgentID
	if in.DispatchMode != "" || in.PreferredAgentID != "" {
		preferredAgentID = strings.TrimSpace(in.PreferredAgentID)
	}
	agentScope := existing.AgentScope
	if strings.TrimSpace(in.AgentScope) != "" {
		agentScope = normalizeAgentScope(in.AgentScope)
	}
	if agentScope == "" {
		agentScope = "all"
	}
	agentIDs := existing.AgentIDs
	if in.AgentIDs != nil {
		agentIDs = dedupeStrings(in.AgentIDs)
	}
	routingHints := strings.TrimSpace(in.RoutingHints)
	if in.DispatchMode == "" && in.AgentScope == "" && in.AgentIDs == nil && in.RoutingHints == "" {
		// Preserve existing routing hints for legacy callers that don't send v2 delegation fields.
		routingHints = existing.RoutingHints
	}

	toolsJSON, _ := json.Marshal(tools)
	skillsJSON, _ := json.Marshal(skills)
	mcpsJSON, _ := json.Marshal(mcps)
	connsJSON, _ := json.Marshal(nonNilStrings(conns))
	agentsJSON, _ := json.Marshal(nonNilStrings(agentIDs))
	now := NowRFC3339()

	_, err = s.db.Exec(`UPDATE bots SET name=?, role=?, avatar=?, system_prompt=?, model_id=?, thinking_level=?, work_dir=?, tools_json=?, skill_ids_json=?, mcp_ids_json=?, connector_ids_json=?, dispatch_mode=?, preferred_agent_id=?, agent_scope=?, agent_ids_json=?, routing_hints=?, config_version=config_version+1, updated_at=? WHERE id=?`,
		name, strings.TrimSpace(in.Role), avatar, strings.TrimSpace(in.SystemPrompt), strings.TrimSpace(in.ModelID), normalizeThinking(in.ThinkingLevel), workDir, string(toolsJSON), string(skillsJSON), string(mcpsJSON), string(connsJSON), dispatchMode, preferredAgentID, agentScope, string(agentsJSON), routingHints, now, id)
	if err != nil {
		return Bot{}, err
	}
	return s.GetBot(id)
}

func (s *Store) DeleteBot(id string) error {
	existing, err := s.GetBot(id)
	if err != nil {
		return err
	}
	if existing.IsDefault {
		return fmt.Errorf("%w: 默认机器人 Kiko 不可删除", ErrForbidden)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM conversations WHERE kind = 'direct' AND bot_id = ?`, id)
	if _, err := tx.Exec(`DELETE FROM bots WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func scanBot(r rowScanner) (Bot, error) {
	var b Bot
	var isDef int
	var toolsJSON, skillsJSON, mcpsJSON, connsJSON, agentsJSON string
	err := r.Scan(
		&b.ID, &b.Name, &b.Role, &b.Avatar, &isDef, &b.SystemPrompt, &b.ModelID, &b.ThinkingLevel, &b.WorkDir,
		&toolsJSON, &skillsJSON, &mcpsJSON, &connsJSON,
		&b.DispatchMode, &b.PreferredAgentID, &b.AgentScope, &agentsJSON, &b.RoutingHints,
		&b.ConfigVersion, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return Bot{}, err
	}
	b.IsDefault = isDef != 0
	b.Tools = []string{}
	b.SkillIDs = []string{}
	b.MCPIDs = []string{}
	b.ConnectorIDs = []string{}
	b.AgentIDs = []string{}
	_ = json.Unmarshal([]byte(toolsJSON), &b.Tools)
	_ = json.Unmarshal([]byte(skillsJSON), &b.SkillIDs)
	_ = json.Unmarshal([]byte(mcpsJSON), &b.MCPIDs)
	_ = json.Unmarshal([]byte(connsJSON), &b.ConnectorIDs)
	_ = json.Unmarshal([]byte(agentsJSON), &b.AgentIDs)
	if b.DispatchMode == "" {
		b.DispatchMode = "auto"
	}
	if b.AgentScope == "" {
		b.AgentScope = "all"
	}
	return b, nil
}

// ---------- Conversations ----------

func (s *Store) ListConversations(kind string) ([]Conversation, error) {
	query := `SELECT id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at FROM conversations`
	args := []any{}
	if kind != "" {
		query += ` WHERE kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY pinned DESC, last_message_at DESC, created_at DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	out := []Conversation{}
	for rows.Next() {
		c, scanErr := scanConversation(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		out = append(out, c)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}
	for i := range out {
		s.enrichConversation(&out[i])
	}
	return out, nil
}

func (s *Store) ListBotTopics(botID string) ([]Conversation, error) {
	rows, err := s.db.Query(`SELECT id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at FROM conversations WHERE kind = 'direct' AND bot_id = ? ORDER BY pinned DESC, last_message_at DESC, created_at DESC`, botID)
	if err != nil {
		return nil, err
	}
	out := []Conversation{}
	for rows.Next() {
		c, scanErr := scanConversation(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		out = append(out, c)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}
	for i := range out {
		s.enrichConversation(&out[i])
	}
	return out, nil
}

func (s *Store) GetConversation(id string) (Conversation, error) {
	row := s.db.QueryRow(`SELECT id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at FROM conversations WHERE id = ?`, id)
	c, err := scanConversation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, ErrNotFound
	}
	if err != nil {
		return Conversation{}, err
	}
	s.enrichConversation(&c)
	return c, nil
}

func (s *Store) enrichConversation(c *Conversation) {
	if c.Kind == "direct" {
		if b, err := s.GetBot(c.BotID); err == nil {
			c.EffectiveWorkDir = b.WorkDir
			c.MemberBotIDs = []string{b.ID}
			c.Members = []Bot{b}
		}
		return
	}
	c.EffectiveWorkDir = c.WorkDir
	rows, err := s.db.Query(`SELECT b.id, b.name, b.role, b.avatar, b.is_default, b.system_prompt, b.model_id, b.thinking_level, b.work_dir, b.tools_json, b.skill_ids_json, b.mcp_ids_json, b.connector_ids_json, b.dispatch_mode, b.preferred_agent_id, b.agent_scope, b.agent_ids_json, b.routing_hints, b.config_version, b.created_at, b.updated_at FROM conversation_members cm JOIN bots b ON b.id = cm.bot_id WHERE cm.conversation_id = ? ORDER BY cm.position ASC, cm.joined_at ASC`, c.ID)
	if err != nil {
		return
	}
	defer rows.Close()
	members := []Bot{}
	memberIDs := []string{}
	for rows.Next() {
		if b, scanErr := scanBot(rows); scanErr == nil {
			members = append(members, b)
			memberIDs = append(memberIDs, b.ID)
		}
	}
	c.Members = members
	c.MemberBotIDs = memberIDs
}

func (s *Store) CreateDirectTopic(botID, title string) (Conversation, error) {
	if _, err := s.GetBot(botID); err != nil {
		return Conversation{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "新话题"
	}
	now := NowRFC3339()
	id := NewID("conv")
	_, err := s.db.Exec(`INSERT INTO conversations (id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at) VALUES (?, 'direct', ?, ?, '', '', 0, 0, '', ?, ?, ?)`,
		id, botID, title, now, now, now)
	if err != nil {
		return Conversation{}, err
	}
	return s.GetConversation(id)
}

type GroupInput struct {
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	MemberBotIDs []string `json:"member_bot_ids"`
	WorkDir      string   `json:"work_dir"`
	MaxRelayHops int      `json:"max_relay_hops"`
}

func (s *Store) CreateGroupConversation(in GroupInput) (Conversation, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return Conversation{}, fmt.Errorf("%w: 群聊名称不能为空", ErrInvalid)
	}
	members := dedupeStrings(in.MemberBotIDs)
	if len(members) < 1 {
		return Conversation{}, fmt.Errorf("%w: 群聊至少需要选择 1 位机器人", ErrInvalid)
	}
	for _, bid := range members {
		if _, err := s.GetBot(bid); err != nil {
			return Conversation{}, fmt.Errorf("%w: 机器人 %s 不存在", ErrInvalid, bid)
		}
	}
	if in.MaxRelayHops <= 0 {
		in.MaxRelayHops = 3
	}
	if in.MaxRelayHops > 8 {
		in.MaxRelayHops = 8
	}

	id := NewID("grp")
	workDir := strings.TrimSpace(in.WorkDir)
	if workDir == "" {
		workDir = filepath.Join(s.groupsDir, id, "workspace")
	} else {
		workDir = expandUserHome(workDir)
		abs, err := filepath.Abs(workDir)
		if err != nil {
			return Conversation{}, fmt.Errorf("%w: 无效的共享目录", ErrInvalid)
		}
		workDir = abs
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return Conversation{}, fmt.Errorf("create group work_dir: %w", err)
	}

	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return Conversation{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`INSERT INTO conversations (id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at) VALUES (?, 'group', '', ?, ?, ?, 0, ?, '', ?, ?, ?)`,
		id, in.Title, strings.TrimSpace(in.Description), workDir, in.MaxRelayHops, now, now, now)
	if err != nil {
		return Conversation{}, err
	}
	for idx, bid := range members {
		if _, err := tx.Exec(`INSERT INTO conversation_members (conversation_id, bot_id, position, joined_at) VALUES (?, ?, ?, ?)`, id, bid, idx, now); err != nil {
			return Conversation{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Conversation{}, err
	}
	return s.GetConversation(id)
}

type ConversationUpdateInput struct {
	Title        *string  `json:"title"`
	Description  *string  `json:"description"`
	WorkDir      *string  `json:"work_dir"`
	MemberBotIDs []string `json:"member_bot_ids"`
	MaxRelayHops *int     `json:"max_relay_hops"`
	Pinned       *bool    `json:"pinned"`
}

func (s *Store) UpdateConversation(id string, in ConversationUpdateInput) (Conversation, error) {
	existing, err := s.GetConversation(id)
	if err != nil {
		return Conversation{}, err
	}
	title := existing.Title
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		title = strings.TrimSpace(*in.Title)
	}
	desc := existing.Description
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	workDir := existing.WorkDir
	if in.WorkDir != nil && existing.Kind == "group" {
		wd := strings.TrimSpace(*in.WorkDir)
		if wd != "" {
			wd = expandUserHome(wd)
			abs, absErr := filepath.Abs(wd)
			if absErr != nil {
				return Conversation{}, fmt.Errorf("%w: 无效的共享目录", ErrInvalid)
			}
			if mkErr := os.MkdirAll(abs, 0o755); mkErr != nil {
				return Conversation{}, mkErr
			}
			workDir = abs
		}
	}
	maxHops := existing.MaxRelayHops
	if in.MaxRelayHops != nil && *in.MaxRelayHops > 0 && *in.MaxRelayHops <= 8 {
		maxHops = *in.MaxRelayHops
	}
	pinned := existing.Pinned
	if in.Pinned != nil {
		pinned = *in.Pinned
	}

	var updatedMembers []string
	if existing.Kind == "group" && len(in.MemberBotIDs) > 0 {
		updatedMembers = dedupeStrings(in.MemberBotIDs)
		for _, bid := range updatedMembers {
			if _, botErr := s.GetBot(bid); botErr != nil {
				return Conversation{}, fmt.Errorf("%w: 机器人 %s 不存在", ErrInvalid, bid)
			}
		}
	}

	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return Conversation{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`UPDATE conversations SET title=?, description=?, work_dir=?, pinned=?, max_relay_hops=?, updated_at=? WHERE id=?`,
		title, desc, workDir, boolInt(pinned), maxHops, now, id)
	if err != nil {
		return Conversation{}, err
	}
	if len(updatedMembers) > 0 {
		if _, err = tx.Exec(`DELETE FROM conversation_members WHERE conversation_id = ?`, id); err != nil {
			return Conversation{}, err
		}
		for idx, bid := range updatedMembers {
			if _, err = tx.Exec(`INSERT INTO conversation_members (conversation_id, bot_id, position, joined_at) VALUES (?, ?, ?, ?)`, id, bid, idx, now); err != nil {
				return Conversation{}, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return Conversation{}, err
	}
	return s.GetConversation(id)
}

func (s *Store) DeleteConversation(id string) error {
	existing, err := s.GetConversation(id)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM conversations WHERE id = ?`, id); err != nil {
		return err
	}
	// Ensure a bot always retains at least one direct topic.
	if existing.Kind == "direct" {
		var count int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM conversations WHERE kind = 'direct' AND bot_id = ?`, existing.BotID).Scan(&count)
		if count == 0 {
			_, _ = s.CreateDirectTopic(existing.BotID, "主对话")
		}
	}
	return nil
}

func (s *Store) ClearConversation(id string) ([]string, error) {
	if _, err := s.GetConversation(id); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT session_dir FROM pi_sessions WHERE conversation_id = ?`, id)
	var dirs []string
	if err == nil {
		for rows.Next() {
			var d string
			if rows.Scan(&d) == nil {
				dirs = append(dirs, d)
			}
		}
		_ = rows.Close()
	}
	now := NowRFC3339()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM tool_calls WHERE conversation_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM messages WHERE conversation_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM pi_sessions WHERE conversation_id = ?`, id)
	_, _ = tx.Exec(`UPDATE conversations SET last_message_preview = '', updated_at = ? WHERE id = ?`, now, id)
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if strings.HasPrefix(d, s.sessionsDir+string(os.PathSeparator)) {
			_ = os.RemoveAll(d)
		}
	}
	return dirs, nil
}

func scanConversation(r rowScanner) (Conversation, error) {
	var c Conversation
	var pinned int
	err := r.Scan(&c.ID, &c.Kind, &c.BotID, &c.Title, &c.Description, &c.WorkDir, &pinned, &c.MaxRelayHops, &c.LastMessagePreview, &c.LastMessageAt, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return Conversation{}, err
	}
	c.Pinned = pinned != 0
	return c, nil
}

// ---------- Pi Sessions ----------

func (s *Store) GetOrCreatePiSession(convID, botID string) (PiSession, error) {
	key := convID + "__" + botID
	var ps PiSession
	err := s.db.QueryRow(`SELECT id, conversation_id, bot_id, native_session_id, session_dir, last_seen_seq, config_version, updated_at FROM pi_sessions WHERE id = ?`, key).
		Scan(&ps.ID, &ps.ConversationID, &ps.BotID, &ps.NativeSessionID, &ps.SessionDir, &ps.LastSeenSeq, &ps.ConfigVersion, &ps.UpdatedAt)
	if err == nil {
		return ps, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PiSession{}, err
	}
	sessionDir := filepath.Join(s.sessionsDir, key)
	if mkErr := os.MkdirAll(sessionDir, 0o700); mkErr != nil {
		return PiSession{}, mkErr
	}
	now := NowRFC3339()
	_, err = s.db.Exec(`INSERT INTO pi_sessions (id, conversation_id, bot_id, native_session_id, session_dir, last_seen_seq, config_version, updated_at) VALUES (?, ?, ?, '', ?, 0, 0, ?)`,
		key, convID, botID, sessionDir, now)
	if err != nil {
		return PiSession{}, err
	}
	return PiSession{
		ID:             key,
		ConversationID: convID,
		BotID:          botID,
		SessionDir:     sessionDir,
		UpdatedAt:      now,
	}, nil
}

func (s *Store) SavePiSessionState(id, nativeSessionID string, configVersion int) error {
	now := NowRFC3339()
	_, err := s.db.Exec(`UPDATE pi_sessions SET native_session_id = ?, config_version = ?, updated_at = ? WHERE id = ?`, nativeSessionID, configVersion, now, id)
	return err
}

func (s *Store) UpdatePiSessionLastSeenSeq(convID, botID string, seq int64) error {
	key := convID + "__" + botID
	now := NowRFC3339()
	_, err := s.db.Exec(`UPDATE pi_sessions SET last_seen_seq = CASE WHEN last_seen_seq < ? THEN ? ELSE last_seen_seq END, updated_at = ? WHERE id = ?`, seq, seq, now, key)
	return err
}

// ---------- Messages & Tool Calls ----------

func (s *Store) CreateMessage(m *Message) error {
	if m.ID == "" {
		m.ID = NewID("msg")
	}
	now := NowRFC3339()
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	m.UpdatedAt = now
	if m.Status == "" {
		m.Status = "completed"
	}
	attJSON, _ := json.Marshal(nonNilAttachments(m.Attachments))
	mentionsJSON, _ := json.Marshal(nonNilStrings(m.Mentions))
	usageJSON := "{}"
	if m.Usage != nil {
		if raw, err := json.Marshal(m.Usage); err == nil {
			usageJSON = string(raw)
		}
	}
	res, err := s.db.Exec(`INSERT INTO messages (id, conversation_id, role, sender_bot_id, sender_name, content, thinking, attachments_json, mentions_json, status, error_text, usage_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.Role, m.SenderBotID, m.SenderName, m.Content, m.Thinking, string(attJSON), string(mentionsJSON), m.Status, m.ErrorText, usageJSON, m.CreatedAt, m.UpdatedAt)
	if err != nil {
		return err
	}
	m.Seq, _ = res.LastInsertId()

	preview := makePreview(m.SenderName, m.Content, m.Attachments)
	if preview != "" {
		_, _ = s.db.Exec(`UPDATE conversations SET last_message_preview = ?, last_message_at = ?, updated_at = ? WHERE id = ?`, preview, m.CreatedAt, now, m.ConversationID)
	} else {
		_, _ = s.db.Exec(`UPDATE conversations SET last_message_at = ?, updated_at = ? WHERE id = ?`, m.CreatedAt, now, m.ConversationID)
	}
	return nil
}

func (s *Store) UpdateMessage(id, content, thinking, status, errorText string, usage *Usage) error {
	now := NowRFC3339()
	usageJSON := "{}"
	if usage != nil {
		if raw, err := json.Marshal(usage); err == nil {
			usageJSON = string(raw)
		}
	}
	_, err := s.db.Exec(`UPDATE messages SET content=?, thinking=?, status=?, error_text=?, usage_json=?, updated_at=? WHERE id=?`,
		content, thinking, status, errorText, usageJSON, now, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(content) != "" {
		var convID, senderName string
		if qErr := s.db.QueryRow(`SELECT conversation_id, sender_name FROM messages WHERE id = ?`, id).Scan(&convID, &senderName); qErr == nil {
			preview := makePreview(senderName, content, nil)
			_, _ = s.db.Exec(`UPDATE conversations SET last_message_preview = ?, last_message_at = ?, updated_at = ? WHERE id = ?`, preview, now, now, convID)
		}
	}
	return nil
}

func (s *Store) UpsertToolCall(tc ToolCall) error {
	argsJSON, _ := json.Marshal(tc.Args)
	if len(argsJSON) == 0 {
		argsJSON = []byte("{}")
	}
	_, err := s.db.Exec(`INSERT INTO tool_calls (id, message_id, conversation_id, bot_id, tool_call_id, tool_name, source_kind, source_name, args_json, result_text, status, is_error, duration_ms, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	tool_name=excluded.tool_name,
	source_kind=excluded.source_kind,
	source_name=excluded.source_name,
	args_json=excluded.args_json,
	result_text=excluded.result_text,
	status=excluded.status,
	is_error=excluded.is_error,
	duration_ms=excluded.duration_ms,
	finished_at=excluded.finished_at`,
		tc.ID, tc.MessageID, tc.ConversationID, tc.BotID, tc.ToolCallID, tc.ToolName, tc.SourceKind, tc.SourceName, string(argsJSON), tc.ResultText, tc.Status, boolInt(tc.IsError), tc.DurationMs, tc.StartedAt, tc.FinishedAt)
	return err
}

func (s *Store) ListMessages(convID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT seq, id, conversation_id, role, sender_bot_id, sender_name, content, thinking, attachments_json, mentions_json, status, error_text, usage_json, created_at, updated_at
FROM (SELECT * FROM messages WHERE conversation_id = ? ORDER BY seq DESC LIMIT ?) ORDER BY seq ASC`, convID, limit)
	if err != nil {
		return nil, err
	}
	return s.hydrateMessages(rows)
}

func (s *Store) ListMessagesSince(convID string, afterSeq int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT seq, id, conversation_id, role, sender_bot_id, sender_name, content, thinking, attachments_json, mentions_json, status, error_text, usage_json, created_at, updated_at
FROM messages WHERE conversation_id = ? AND seq > ? ORDER BY seq ASC LIMIT ?`, convID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	return s.hydrateMessages(rows)
}

func (s *Store) hydrateMessages(rows *sql.Rows) ([]Message, error) {
	msgs := []Message{}
	byID := map[string]int{}
	for rows.Next() {
		var m Message
		var attJSON, mentionsJSON, usageJSON string
		if err := rows.Scan(&m.Seq, &m.ID, &m.ConversationID, &m.Role, &m.SenderBotID, &m.SenderName, &m.Content, &m.Thinking, &attJSON, &mentionsJSON, &m.Status, &m.ErrorText, &usageJSON, &m.CreatedAt, &m.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.Attachments = []Attachment{}
		m.Mentions = []string{}
		m.ToolCalls = []ToolCall{}
		_ = json.Unmarshal([]byte(attJSON), &m.Attachments)
		_ = json.Unmarshal([]byte(mentionsJSON), &m.Mentions)
		if usageJSON != "" && usageJSON != "{}" {
			var u Usage
			if json.Unmarshal([]byte(usageJSON), &u) == nil && (u.Input > 0 || u.Output > 0 || u.TotalTokens > 0) {
				m.Usage = &u
			}
		}
		byID[m.ID] = len(msgs)
		msgs = append(msgs, m)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}
	if len(msgs) == 0 {
		return msgs, nil
	}

	botAvatars := map[string]string{}
	if avRows, err := s.db.Query(`SELECT id, avatar FROM bots`); err == nil {
		for avRows.Next() {
			var id, av string
			if avRows.Scan(&id, &av) == nil {
				botAvatars[id] = av
			}
		}
		_ = avRows.Close()
	}
	for i := range msgs {
		if msgs[i].SenderBotID != "" {
			msgs[i].SenderAvatar = botAvatars[msgs[i].SenderBotID]
		}
	}

	convID := msgs[0].ConversationID
	tcRows, err := s.db.Query(`SELECT id, message_id, conversation_id, bot_id, tool_call_id, tool_name, source_kind, source_name, args_json, result_text, status, is_error, duration_ms, started_at, finished_at FROM tool_calls WHERE conversation_id = ? ORDER BY started_at ASC`, convID)
	if err != nil {
		return msgs, nil
	}
	defer func() { _ = tcRows.Close() }()
	for tcRows.Next() {
		var tc ToolCall
		var argsJSON string
		var isErr int
		if err := tcRows.Scan(&tc.ID, &tc.MessageID, &tc.ConversationID, &tc.BotID, &tc.ToolCallID, &tc.ToolName, &tc.SourceKind, &tc.SourceName, &argsJSON, &tc.ResultText, &tc.Status, &isErr, &tc.DurationMs, &tc.StartedAt, &tc.FinishedAt); err != nil {
			continue
		}
		tc.IsError = isErr != 0
		var args any
		if json.Unmarshal([]byte(argsJSON), &args) == nil {
			tc.Args = args
		}
		if idx, ok := byID[tc.MessageID]; ok {
			msgs[idx].ToolCalls = append(msgs[idx].ToolCalls, tc)
		}
	}
	return msgs, nil
}

// ---------- Helpers ----------

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilAttachments(in []Attachment) []Attachment {
	if in == nil {
		return []Attachment{}
	}
	return in
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func expandUserHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func makePreview(sender, content string, atts []Attachment) string {
	text := strings.TrimSpace(content)
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	if text == "" && len(atts) > 0 {
		text = fmt.Sprintf("[附件] %s", atts[0].Name)
	}
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 72 {
		text = string(runes[:72]) + "…"
	}
	if sender != "" && sender != "你" {
		return sender + ": " + text
	}
	return text
}
