package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type WorkerAgentInput struct {
	Preset         string            `json:"preset"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	Capabilities   []string          `json:"capabilities"`
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	Env            map[string]string `json:"env"`
	RemoveEnvKeys  []string          `json:"remove_env_keys"`
	PermissionMode string            `json:"permission_mode"`
	TimeoutSec     int               `json:"timeout_sec"`
	Enabled        *bool             `json:"enabled"`
}

func normalizeAgentPreset(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "codex", "claude-code", "agy", "workbuddy", "custom":
		return strings.ToLower(strings.TrimSpace(p))
	default:
		return "custom"
	}
}

func normalizePermissionMode(m string) string {
	switch strings.TrimSpace(m) {
	case "auto_workspace", "auto_all", "ask_always":
		return strings.TrimSpace(m)
	default:
		return "auto_workspace"
	}
}

func isSensitiveEnvKey(k string) bool {
	u := strings.ToUpper(strings.TrimSpace(k))
	for _, token := range []string{"KEY", "TOKEN", "SECRET", "PASS", "AUTH", "CREDENTIAL"} {
		if strings.Contains(u, token) {
			return true
		}
	}
	return false
}

func buildEnvPreviews(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		if isSensitiveEnvKey(k) {
			out[k] = MaskSecret(v)
		} else {
			out[k] = v
		}
	}
	return out
}

func (s *Store) ListWorkerAgents() ([]WorkerAgent, error) {
	rows, err := s.db.Query(`SELECT id, preset, name, description, capabilities_json, command, args_json, env_json, permission_mode, timeout_sec, enabled, status, last_error, last_tested_at, created_at, updated_at FROM worker_agents ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkerAgent{}
	for rows.Next() {
		a, scanErr := scanWorkerAgent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetWorkerAgent(id string) (WorkerAgent, error) {
	row := s.db.QueryRow(`SELECT id, preset, name, description, capabilities_json, command, args_json, env_json, permission_mode, timeout_sec, enabled, status, last_error, last_tested_at, created_at, updated_at FROM worker_agents WHERE id = ?`, id)
	a, err := scanWorkerAgent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkerAgent{}, ErrNotFound
	}
	return a, err
}

// GetWorkerAgentsForBot resolves which enabled WorkerAgents a Bot is allowed to dispatch work to.
func (s *Store) GetWorkerAgentsForBot(bot Bot) ([]WorkerAgent, error) {
	if normalizeDispatchMode(bot.DispatchMode) == "self_only" {
		return nil, nil
	}
	all, err := s.ListWorkerAgents()
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	restrict := normalizeAgentScope(bot.AgentScope) == "selected"
	for _, id := range bot.AgentIDs {
		allowed[id] = true
	}
	out := make([]WorkerAgent, 0, len(all))
	for _, a := range all {
		if !a.Enabled {
			continue
		}
		if restrict && !allowed[a.ID] {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) CreateWorkerAgent(in WorkerAgentInput) (WorkerAgent, error) {
	name := strings.TrimSpace(in.Name)
	cmd := strings.TrimSpace(in.Command)
	if name == "" {
		return WorkerAgent{}, fmt.Errorf("%w: Agent 名称不能为空", ErrInvalid)
	}
	if cmd == "" {
		return WorkerAgent{}, fmt.Errorf("%w: ACP 启动命令不能为空", ErrInvalid)
	}
	preset := normalizeAgentPreset(in.Preset)
	perm := normalizePermissionMode(in.PermissionMode)
	timeout := in.TimeoutSec
	if timeout <= 0 {
		timeout = 600
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	caps := cleanTags(in.Capabilities)
	args := nonNilStrings(in.Args)
	env := map[string]string{}
	for k, v := range in.Env {
		k = strings.TrimSpace(k)
		if k != "" && strings.TrimSpace(v) != "" {
			env[k] = v
		}
	}

	capsJSON, _ := json.Marshal(caps)
	argsJSON, _ := json.Marshal(args)
	envJSON, _ := json.Marshal(env)
	now := NowRFC3339()
	id := NewID("agt")

	_, err := s.db.Exec(`INSERT INTO worker_agents (id, preset, name, description, capabilities_json, command, args_json, env_json, permission_mode, timeout_sec, enabled, status, last_error, last_tested_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'unconfigured', '', '', ?, ?)`,
		id, preset, name, strings.TrimSpace(in.Description), string(capsJSON), cmd, string(argsJSON), string(envJSON), perm, timeout, boolInt(enabled), now, now)
	if err != nil {
		return WorkerAgent{}, err
	}
	s.bumpAllBotsConfigVersion()
	return s.GetWorkerAgent(id)
}

func (s *Store) UpdateWorkerAgent(id string, in WorkerAgentInput) (WorkerAgent, error) {
	existing, err := s.GetWorkerAgent(id)
	if err != nil {
		return WorkerAgent{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" {
		cmd = existing.Command
	}
	preset := existing.Preset
	if strings.TrimSpace(in.Preset) != "" {
		preset = normalizeAgentPreset(in.Preset)
	}
	perm := existing.PermissionMode
	if strings.TrimSpace(in.PermissionMode) != "" {
		perm = normalizePermissionMode(in.PermissionMode)
	}
	timeout := in.TimeoutSec
	if timeout <= 0 {
		timeout = existing.TimeoutSec
		if timeout <= 0 {
			timeout = 600
		}
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	caps := existing.Capabilities
	if in.Capabilities != nil {
		caps = cleanTags(in.Capabilities)
	}
	args := existing.Args
	if in.Args != nil {
		args = nonNilStrings(in.Args)
	}
	// Merge env preserving existing secret values unless overwritten or explicitly removed.
	env := make(map[string]string, len(existing.Env))
	for k, v := range existing.Env {
		env[k] = v
	}
	for _, rk := range in.RemoveEnvKeys {
		delete(env, strings.TrimSpace(rk))
	}
	for k, v := range in.Env {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if strings.TrimSpace(v) == "" {
			// Empty value for an existing secret key preserves the stored secret.
			if _, ok := env[k]; !ok {
				continue
			}
			if !isSensitiveEnvKey(k) {
				delete(env, k)
			}
			continue
		}
		if isSensitiveEnvKey(k) && strings.Contains(v, "••••") {
			continue
		}
		env[k] = v
	}

	capsJSON, _ := json.Marshal(nonNilStrings(caps))
	argsJSON, _ := json.Marshal(nonNilStrings(args))
	envJSON, _ := json.Marshal(env)
	now := NowRFC3339()

	_, err = s.db.Exec(`UPDATE worker_agents SET preset=?, name=?, description=?, capabilities_json=?, command=?, args_json=?, env_json=?, permission_mode=?, timeout_sec=?, enabled=?, updated_at=? WHERE id=?`,
		preset, name, strings.TrimSpace(in.Description), string(capsJSON), cmd, string(argsJSON), string(envJSON), perm, timeout, boolInt(enabled), now, id)
	if err != nil {
		return WorkerAgent{}, err
	}
	s.bumpAllBotsConfigVersion()
	return s.GetWorkerAgent(id)
}

func (s *Store) RecordWorkerAgentStatus(id, status, lastErr string) error {
	now := NowRFC3339()
	_, err := s.db.Exec(`UPDATE worker_agents SET status=?, last_error=?, last_tested_at=?, updated_at=? WHERE id=?`, status, lastErr, now, now, id)
	return err
}

func (s *Store) DeleteWorkerAgent(id string) error {
	if _, err := s.GetWorkerAgent(id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM worker_agents WHERE id = ?`, id); err != nil {
		return err
	}
	bots, _ := s.ListBots()
	now := NowRFC3339()
	for _, b := range bots {
		changed := false
		filtered := make([]string, 0, len(b.AgentIDs))
		for _, aid := range b.AgentIDs {
			if aid == id {
				changed = true
				continue
			}
			filtered = append(filtered, aid)
		}
		pref := b.PreferredAgentID
		if pref == id {
			pref = ""
			changed = true
		}
		if changed {
			raw, _ := json.Marshal(filtered)
			_, _ = s.db.Exec(`UPDATE bots SET agent_ids_json=?, preferred_agent_id=?, config_version=config_version+1, updated_at=? WHERE id=?`, string(raw), pref, now, b.ID)
		}
	}
	s.bumpAllBotsConfigVersion()
	return nil
}

func (s *Store) bumpAllBotsConfigVersion() {
	now := NowRFC3339()
	_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
}

func scanWorkerAgent(r rowScanner) (WorkerAgent, error) {
	var a WorkerAgent
	var capsJSON, argsJSON, envJSON string
	var enabled int
	err := r.Scan(
		&a.ID, &a.Preset, &a.Name, &a.Description, &capsJSON, &a.Command, &argsJSON, &envJSON,
		&a.PermissionMode, &a.TimeoutSec, &enabled, &a.Status, &a.LastError, &a.LastTestedAt,
		&a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return WorkerAgent{}, err
	}
	a.Enabled = enabled != 0
	a.Capabilities = []string{}
	a.Args = []string{}
	a.Env = map[string]string{}
	_ = json.Unmarshal([]byte(capsJSON), &a.Capabilities)
	_ = json.Unmarshal([]byte(argsJSON), &a.Args)
	_ = json.Unmarshal([]byte(envJSON), &a.Env)
	a.EnvPreviews = buildEnvPreviews(a.Env)
	return a, nil
}

func cleanTags(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// ---------- Agent Runs ----------

func (s *Store) CreateAgentRun(run *AgentRun) error {
	if run.ID == "" {
		run.ID = NewID("arun")
	}
	if run.StartedAt == "" {
		run.StartedAt = NowRFC3339()
	}
	if run.Status == "" {
		run.Status = "running"
	}
	if run.Events == nil {
		run.Events = []AgentRunEvent{}
	}
	eventsJSON, _ := json.Marshal(run.Events)
	_, err := s.db.Exec(`INSERT INTO agent_runs (id, conversation_id, message_id, bot_id, agent_id, agent_name, agent_preset, acp_session_id, cwd, task_prompt, status, output_text, thinking_text, events_json, error_text, duration_ms, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ConversationID, run.MessageID, run.BotID, run.AgentID, run.AgentName, run.AgentPreset,
		run.ACPSessionID, run.Cwd, run.TaskPrompt, run.Status, run.OutputText, run.ThinkingText,
		string(eventsJSON), run.ErrorText, run.DurationMs, run.StartedAt, run.FinishedAt)
	return err
}

func (s *Store) UpdateAgentRun(run AgentRun) error {
	if run.Events == nil {
		run.Events = []AgentRunEvent{}
	}
	eventsJSON, _ := json.Marshal(run.Events)
	_, err := s.db.Exec(`UPDATE agent_runs SET acp_session_id=?, status=?, output_text=?, thinking_text=?, events_json=?, error_text=?, duration_ms=?, finished_at=? WHERE id=?`,
		run.ACPSessionID, run.Status, run.OutputText, run.ThinkingText, string(eventsJSON), run.ErrorText, run.DurationMs, run.FinishedAt, run.ID)
	return err
}

func (s *Store) GetAgentRun(id string) (AgentRun, error) {
	row := s.db.QueryRow(`SELECT id, conversation_id, message_id, bot_id, agent_id, agent_name, agent_preset, acp_session_id, cwd, task_prompt, status, output_text, thinking_text, events_json, error_text, duration_ms, started_at, finished_at FROM agent_runs WHERE id = ?`, id)
	run, err := scanAgentRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRun{}, ErrNotFound
	}
	return run, err
}

func (s *Store) ListAgentRunsByConversation(convID string, limit int) ([]AgentRun, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id, conversation_id, message_id, bot_id, agent_id, agent_name, agent_preset, acp_session_id, cwd, task_prompt, status, output_text, thinking_text, events_json, error_text, duration_ms, started_at, finished_at FROM agent_runs WHERE conversation_id = ? ORDER BY started_at ASC LIMIT ?`, convID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRun{}
	for rows.Next() {
		r, scanErr := scanAgentRun(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanAgentRun(r rowScanner) (AgentRun, error) {
	var run AgentRun
	var eventsJSON string
	err := r.Scan(
		&run.ID, &run.ConversationID, &run.MessageID, &run.BotID, &run.AgentID, &run.AgentName, &run.AgentPreset,
		&run.ACPSessionID, &run.Cwd, &run.TaskPrompt, &run.Status, &run.OutputText, &run.ThinkingText,
		&eventsJSON, &run.ErrorText, &run.DurationMs, &run.StartedAt, &run.FinishedAt,
	)
	if err != nil {
		return AgentRun{}, err
	}
	run.Events = []AgentRunEvent{}
	_ = json.Unmarshal([]byte(eventsJSON), &run.Events)
	return run, nil
}
