package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type IMChannelInput struct {
	Platform    string            `json:"platform"`
	Name        string            `json:"name"`
	BotID       string            `json:"bot_id"`
	TriggerMode string            `json:"trigger_mode"`
	Config      map[string]string `json:"config"`
	Secrets     map[string]string `json:"secrets"`
	Enabled     *bool             `json:"enabled"`
}

func normalizeIMPlatform(p string) (string, error) {
	p = strings.ToLower(strings.TrimSpace(p))
	switch p {
	case "feishu", "dingtalk", "wecom", "telegram":
		return p, nil
	default:
		return "", fmt.Errorf("%w: 不支持的 IM 平台 %q", ErrInvalid, p)
	}
}

func normalizeTriggerMode(m string) string {
	switch strings.TrimSpace(m) {
	case "mention_in_group", "direct_only", "all_messages":
		return strings.TrimSpace(m)
	default:
		return "mention_in_group"
	}
}

func (s *Store) ListIMChannels() ([]IMChannel, error) {
	rows, err := s.db.Query(`SELECT id, platform, name, bot_id, trigger_mode, config_json, secrets_json, enabled, status, bot_identity, last_error, last_event_at, message_count, created_at, updated_at FROM im_channels ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IMChannel{}
	for rows.Next() {
		ch, scanErr := scanIMChannel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (s *Store) GetIMChannel(id string) (IMChannel, error) {
	row := s.db.QueryRow(`SELECT id, platform, name, bot_id, trigger_mode, config_json, secrets_json, enabled, status, bot_identity, last_error, last_event_at, message_count, created_at, updated_at FROM im_channels WHERE id = ?`, id)
	ch, err := scanIMChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return IMChannel{}, ErrNotFound
	}
	return ch, err
}

func (s *Store) CreateIMChannel(in IMChannelInput) (IMChannel, error) {
	platform, err := normalizeIMPlatform(in.Platform)
	if err != nil {
		return IMChannel{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = strings.ToUpper(platform)
	}
	botID := strings.TrimSpace(in.BotID)
	if botID == "" {
		botID = DefaultKikoBotID
	}
	if _, err := s.GetBot(botID); err != nil {
		return IMChannel{}, fmt.Errorf("%w: 绑定的 Bot 不存在", ErrInvalid)
	}
	triggerMode := normalizeTriggerMode(in.TriggerMode)
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	cfg := cleanStringMap(in.Config)
	sec := cleanStringMap(in.Secrets)
	cfgJSON, _ := json.Marshal(cfg)
	secJSON, _ := json.Marshal(sec)
	now := NowRFC3339()
	id := NewID("imch")

	_, err = s.db.Exec(`INSERT INTO im_channels (id, platform, name, bot_id, trigger_mode, config_json, secrets_json, enabled, status, bot_identity, last_error, last_event_at, message_count, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'disconnected', '', '', '', 0, ?, ?)`,
		id, platform, name, botID, triggerMode, string(cfgJSON), string(secJSON), boolInt(enabled), now, now)
	if err != nil {
		return IMChannel{}, err
	}
	return s.GetIMChannel(id)
}

func (s *Store) UpdateIMChannel(id string, in IMChannelInput) (IMChannel, error) {
	existing, err := s.GetIMChannel(id)
	if err != nil {
		return IMChannel{}, err
	}
	platform := existing.Platform
	if strings.TrimSpace(in.Platform) != "" {
		p, pErr := normalizeIMPlatform(in.Platform)
		if pErr != nil {
			return IMChannel{}, pErr
		}
		platform = p
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	botID := strings.TrimSpace(in.BotID)
	if botID == "" {
		botID = existing.BotID
	}
	if _, err := s.GetBot(botID); err != nil {
		return IMChannel{}, fmt.Errorf("%w: 绑定的 Bot 不存在", ErrInvalid)
	}
	triggerMode := existing.TriggerMode
	if strings.TrimSpace(in.TriggerMode) != "" {
		triggerMode = normalizeTriggerMode(in.TriggerMode)
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	cfg := existing.Config
	if in.Config != nil {
		cfg = cleanStringMap(in.Config)
	}
	// Preserve existing secrets when omitted or empty/masked.
	sec := make(map[string]string, len(existing.Secrets))
	for k, v := range existing.Secrets {
		sec[k] = v
	}
	for k, v := range in.Secrets {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" || strings.Contains(v, "••••") {
			continue
		}
		sec[k] = v
	}
	cfgJSON, _ := json.Marshal(cfg)
	secJSON, _ := json.Marshal(sec)
	now := NowRFC3339()

	_, err = s.db.Exec(`UPDATE im_channels SET platform=?, name=?, bot_id=?, trigger_mode=?, config_json=?, secrets_json=?, enabled=?, updated_at=? WHERE id=?`,
		platform, name, botID, triggerMode, string(cfgJSON), string(secJSON), boolInt(enabled), now, id)
	if err != nil {
		return IMChannel{}, err
	}
	return s.GetIMChannel(id)
}

func (s *Store) RecordIMChannelStatus(id, status, botIdentity, lastErr string) error {
	now := NowRFC3339()
	if botIdentity != "" {
		_, err := s.db.Exec(`UPDATE im_channels SET status=?, bot_identity=?, last_error=?, updated_at=? WHERE id=?`,
			status, botIdentity, lastErr, now, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE im_channels SET status=?, last_error=?, updated_at=? WHERE id=?`,
		status, lastErr, now, id)
	return err
}

func (s *Store) RecordIMChannelInbound(id string) error {
	now := NowRFC3339()
	_, err := s.db.Exec(`UPDATE im_channels SET message_count = message_count + 1, last_event_at = ?, updated_at = ? WHERE id = ?`,
		now, now, id)
	return err
}

func (s *Store) DeleteIMChannel(id string) error {
	if _, err := s.GetIMChannel(id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM im_channels WHERE id = ?`, id)
	return err
}

// GetOrCreateIMChatConversation maps an external IM chat (channel_id + external_chat_id)
// to a dedicated topic conversation under the bound Bot so IM threads appear cleanly in Web UI too.
func (s *Store) GetOrCreateIMChatConversation(channelID, botID, externalChatID, chatType, title string) (Conversation, error) {
	var convID string
	err := s.db.QueryRow(`SELECT conversation_id FROM im_chat_bindings WHERE channel_id = ? AND external_chat_id = ?`, channelID, externalChatID).Scan(&convID)
	if err == nil && convID != "" {
		conv, getErr := s.GetConversation(convID)
		if getErr == nil && conv.BotID == botID {
			return conv, nil
		}
		// Binding points to a deleted conv or old bot: clean up and rebind cleanly.
		_, _ = s.db.Exec(`DELETE FROM im_chat_bindings WHERE channel_id = ? AND external_chat_id = ?`, channelID, externalChatID)
	}
	if strings.TrimSpace(title) == "" {
		title = "IM 对话"
	}
	conv, err := s.CreateDirectTopic(botID, title)
	if err != nil {
		return Conversation{}, err
	}
	now := NowRFC3339()
	_, err = s.db.Exec(`INSERT OR REPLACE INTO im_chat_bindings (channel_id, external_chat_id, chat_type, chat_title, conversation_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		channelID, externalChatID, chatType, title, conv.ID, now, now)
	if err != nil {
		return Conversation{}, err
	}
	return conv, nil
}

func scanIMChannel(r rowScanner) (IMChannel, error) {
	var ch IMChannel
	var cfgJSON, secJSON string
	var enabled int
	err := r.Scan(
		&ch.ID, &ch.Platform, &ch.Name, &ch.BotID, &ch.TriggerMode,
		&cfgJSON, &secJSON, &enabled, &ch.Status, &ch.BotIdentity,
		&ch.LastError, &ch.LastEventAt, &ch.MessageCount, &ch.CreatedAt, &ch.UpdatedAt,
	)
	if err != nil {
		return IMChannel{}, err
	}
	ch.Enabled = enabled != 0
	ch.Config = map[string]string{}
	ch.Secrets = map[string]string{}
	_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
	_ = json.Unmarshal([]byte(secJSON), &ch.Secrets)
	ch.SecretPreviews = make(map[string]string, len(ch.Secrets))
	for k, v := range ch.Secrets {
		if strings.TrimSpace(v) != "" {
			ch.HasSecrets = true
			ch.SecretPreviews[k] = MaskSecret(v)
		}
	}
	return ch, nil
}

