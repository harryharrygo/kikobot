package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type ConnectorInput struct {
	Provider     string            `json:"provider"`
	Name         string            `json:"name"`
	AuthMode     string            `json:"auth_mode"`
	Config       map[string]string `json:"config"`
	Secrets      map[string]string `json:"secrets"`
	AccountLabel string            `json:"account_label"`
	Enabled      *bool             `json:"enabled"`
	BotIDs       []string          `json:"bot_ids"`
}

func (s *Store) ListConnectors() ([]Connector, error) {
	rows, err := s.db.Query(`SELECT id, provider, name, auth_mode, config_json, secrets_json, account_label, status, last_error, last_tested_at, enabled, created_at, updated_at FROM connectors ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	out := []Connector{}
	for rows.Next() {
		c, scanErr := scanConnector(rows)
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

	bots, _ := s.ListBots()
	connBots := map[string][]string{}
	for _, b := range bots {
		for _, cid := range b.ConnectorIDs {
			connBots[cid] = append(connBots[cid], b.ID)
		}
	}
	for i := range out {
		out[i].BotIDs = nonNilStrings(connBots[out[i].ID])
	}
	return out, nil
}

func (s *Store) GetConnector(id string) (Connector, error) {
	row := s.db.QueryRow(`SELECT id, provider, name, auth_mode, config_json, secrets_json, account_label, status, last_error, last_tested_at, enabled, created_at, updated_at FROM connectors WHERE id = ?`, id)
	c, err := scanConnector(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Connector{}, ErrNotFound
	}
	if err != nil {
		return Connector{}, err
	}
	bots, _ := s.ListBots()
	ids := []string{}
	for _, b := range bots {
		for _, cid := range b.ConnectorIDs {
			if cid == c.ID {
				ids = append(ids, b.ID)
				break
			}
		}
	}
	c.BotIDs = ids
	return c, nil
}

func (s *Store) GetConnectorsByIDs(ids []string) ([]Connector, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.ListConnectors()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Connector, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	out := make([]Connector, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if c, ok := byID[id]; ok && c.Enabled {
			seen[id] = true
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *Store) CreateConnector(in ConnectorInput) (Connector, error) {
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	in.Name = strings.TrimSpace(in.Name)
	in.AuthMode = strings.ToLower(strings.TrimSpace(in.AuthMode))
	if in.Provider == "" {
		return Connector{}, fmt.Errorf("%w: provider 不能为空", ErrInvalid)
	}
	if in.Name == "" {
		in.Name = in.Provider
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	cfgMap := cleanStringMap(in.Config)
	secMap := cleanStringMap(in.Secrets)
	cfgJSON, _ := json.Marshal(cfgMap)
	secJSON, _ := json.Marshal(secMap)
	now := NowRFC3339()
	id := NewID("conn")

	status := "pending"
	if in.AuthMode == "none" {
		status = "connected"
	}

	_, err := s.db.Exec(`INSERT INTO connectors (id, provider, name, auth_mode, config_json, secrets_json, account_label, status, last_error, last_tested_at, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, ?, ?)`,
		id, in.Provider, in.Name, in.AuthMode, string(cfgJSON), string(secJSON), strings.TrimSpace(in.AccountLabel), status, boolInt(enabled), now, now)
	if err != nil {
		return Connector{}, err
	}

	// Bind to requested bots (or default Kiko if BotIDs omitted on creation).
	targetBots := in.BotIDs
	if targetBots == nil {
		targetBots = []string{DefaultKikoBotID}
	}
	if len(targetBots) > 0 {
		_ = s.SetConnectorBots(id, targetBots)
	}
	return s.GetConnector(id)
}

func (s *Store) UpdateConnector(id string, in ConnectorInput) (Connector, error) {
	existing, err := s.GetConnector(id)
	if err != nil {
		return Connector{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	authMode := strings.ToLower(strings.TrimSpace(in.AuthMode))
	if authMode == "" {
		authMode = existing.AuthMode
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	// Merge config & secrets: empty secret values keep existing saved secrets!
	cfgMap := map[string]string{}
	for k, v := range existing.Config {
		cfgMap[k] = v
	}
	for k, v := range in.Config {
		cfgMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}

	secMap := map[string]string{}
	for k, v := range existing.Secrets {
		secMap[k] = v
	}
	for k, v := range in.Secrets {
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key == "" {
			continue
		}
		if val != "" {
			secMap[key] = val
		}
	}

	accountLabel := existing.AccountLabel
	if strings.TrimSpace(in.AccountLabel) != "" {
		accountLabel = strings.TrimSpace(in.AccountLabel)
	}

	cfgJSON, _ := json.Marshal(cfgMap)
	secJSON, _ := json.Marshal(secMap)
	now := NowRFC3339()

	_, err = s.db.Exec(`UPDATE connectors SET name=?, auth_mode=?, config_json=?, secrets_json=?, account_label=?, enabled=?, updated_at=? WHERE id=?`,
		name, authMode, string(cfgJSON), string(secJSON), accountLabel, boolInt(enabled), now, id)
	if err != nil {
		return Connector{}, err
	}
	if in.BotIDs != nil {
		_ = s.SetConnectorBots(id, in.BotIDs)
	} else {
		_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
	}
	return s.GetConnector(id)
}

func (s *Store) UpdateConnectorRuntimeSecrets(id string, secretUpdates map[string]string, accountLabel, status, lastError string) error {
	existing, err := s.GetConnector(id)
	if err != nil {
		return err
	}
	secMap := map[string]string{}
	for k, v := range existing.Secrets {
		secMap[k] = v
	}
	for k, v := range secretUpdates {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			secMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if accountLabel == "" {
		accountLabel = existing.AccountLabel
	}
	secJSON, _ := json.Marshal(secMap)
	now := NowRFC3339()
	_, err = s.db.Exec(`UPDATE connectors SET secrets_json=?, account_label=?, status=?, last_error=?, last_tested_at=?, updated_at=? WHERE id=?`,
		string(secJSON), accountLabel, status, lastError, now, now, id)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
	return nil
}

func (s *Store) RecordConnectorStatus(id, status, accountLabel, lastError string) error {
	now := NowRFC3339()
	if strings.TrimSpace(accountLabel) != "" {
		_, err := s.db.Exec(`UPDATE connectors SET status=?, account_label=?, last_error=?, last_tested_at=?, updated_at=? WHERE id=?`,
			status, strings.TrimSpace(accountLabel), lastError, now, now, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE connectors SET status=?, last_error=?, last_tested_at=?, updated_at=? WHERE id=?`,
		status, lastError, now, now, id)
	return err
}

func (s *Store) SetConnectorBots(connectorID string, botIDs []string) error {
	bots, err := s.ListBots()
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, bid := range botIDs {
		want[strings.TrimSpace(bid)] = true
	}
	now := NowRFC3339()
	for _, b := range bots {
		has := false
		for _, cid := range b.ConnectorIDs {
			if cid == connectorID {
				has = true
				break
			}
		}
		shouldHave := want[b.ID]
		if has == shouldHave {
			continue
		}
		next := make([]string, 0, len(b.ConnectorIDs)+1)
		for _, cid := range b.ConnectorIDs {
			if cid != connectorID {
				next = append(next, cid)
			}
		}
		if shouldHave {
			next = append(next, connectorID)
		}
		raw, _ := json.Marshal(next)
		_, _ = s.db.Exec(`UPDATE bots SET connector_ids_json = ?, config_version = config_version + 1, updated_at = ? WHERE id = ?`, string(raw), now, b.ID)
	}
	return nil
}

func (s *Store) DeleteConnector(id string) error {
	if _, err := s.GetConnector(id); err != nil {
		return err
	}
	if err := s.SetConnectorBots(id, []string{}); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM connectors WHERE id = ?`, id)
	return err
}

func scanConnector(r rowScanner) (Connector, error) {
	var c Connector
	var cfgJSON, secJSON string
	var enabled int
	err := r.Scan(&c.ID, &c.Provider, &c.Name, &c.AuthMode, &cfgJSON, &secJSON, &c.AccountLabel, &c.Status, &c.LastError, &c.LastTestedAt, &enabled, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return Connector{}, err
	}
	c.Enabled = enabled != 0
	c.Config = map[string]string{}
	c.Secrets = map[string]string{}
	c.SecretPreviews = map[string]string{}
	_ = json.Unmarshal([]byte(cfgJSON), &c.Config)
	_ = json.Unmarshal([]byte(secJSON), &c.Secrets)
	for k, v := range c.Secrets {
		if strings.TrimSpace(v) != "" {
			c.HasSecrets = true
			c.SecretPreviews[k] = MaskSecret(v)
		}
	}
	return c, nil
}

func cleanStringMap(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// ---------- Global Product-level OAuth App Configs ----------

var knownOAuthAppProviders = []string{"google", "github", "slack"}

func oauthAppEnvFallback(provider string) (clientID, clientSecret string) {
	prefix := "KIKOBOT_" + strings.ToUpper(provider) + "_"
	return strings.TrimSpace(os.Getenv(prefix + "CLIENT_ID")), strings.TrimSpace(os.Getenv(prefix + "CLIENT_SECRET"))
}

func (s *Store) GetOAuthApp(provider string) (OAuthAppConfig, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	var cfg OAuthAppConfig
	cfg.Provider = provider
	err := s.db.QueryRow(`SELECT client_id, client_secret, updated_at FROM oauth_apps WHERE provider = ?`, provider).
		Scan(&cfg.ClientID, &cfg.ClientSecret, &cfg.UpdatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return OAuthAppConfig{}, err
	}
	if strings.TrimSpace(cfg.ClientID) != "" {
		cfg.Source = "db"
	} else {
		envID, envSec := oauthAppEnvFallback(provider)
		if envID != "" {
			cfg.ClientID = envID
			cfg.ClientSecret = envSec
			cfg.Source = "env"
		} else {
			cfg.Source = "none"
		}
	}
	cfg.HasSecret = strings.TrimSpace(cfg.ClientSecret) != ""
	cfg.SecretPreview = MaskSecret(cfg.ClientSecret)
	cfg.Configured = strings.TrimSpace(cfg.ClientID) != "" && cfg.HasSecret
	return cfg, nil
}

func (s *Store) ListOAuthApps() ([]OAuthAppConfig, error) {
	out := make([]OAuthAppConfig, 0, len(knownOAuthAppProviders))
	for _, p := range knownOAuthAppProviders {
		cfg, err := s.GetOAuthApp(p)
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}
	return out, nil
}

func (s *Store) SaveOAuthApp(provider, clientID, clientSecret string, clearSecret bool) (OAuthAppConfig, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	switch provider {
	case "google", "github", "slack":
	default:
		return OAuthAppConfig{}, fmt.Errorf("%w: 不支持的 OAuth 应用类型 %q", ErrInvalid, provider)
	}
	existing, _ := s.GetOAuthApp(provider)
	cid := strings.TrimSpace(clientID)
	sec := strings.TrimSpace(clientSecret)
	if clearSecret {
		sec = ""
	} else if sec == "" && existing.Source == "db" {
		sec = existing.ClientSecret
	}
	now := NowRFC3339()
	if cid == "" && sec == "" {
		_, _ = s.db.Exec(`DELETE FROM oauth_apps WHERE provider = ?`, provider)
		return s.GetOAuthApp(provider)
	}
	_, err := s.db.Exec(`INSERT INTO oauth_apps (provider, client_id, client_secret, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(provider) DO UPDATE SET client_id=excluded.client_id, client_secret=excluded.client_secret, updated_at=excluded.updated_at`,
		provider, cid, sec, now)
	if err != nil {
		return OAuthAppConfig{}, err
	}
	return s.GetOAuthApp(provider)
}

func (s *Store) UpdateConnectorConfigAndSecrets(id string, configUpdates, secretUpdates map[string]string, accountLabel, status, lastError string) error {
	existing, err := s.GetConnector(id)
	if err != nil {
		return err
	}
	cfgMap := map[string]string{}
	for k, v := range existing.Config {
		cfgMap[k] = v
	}
	for k, v := range configUpdates {
		if strings.TrimSpace(k) != "" {
			cfgMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	secMap := map[string]string{}
	for k, v := range existing.Secrets {
		secMap[k] = v
	}
	for k, v := range secretUpdates {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			secMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if strings.TrimSpace(accountLabel) == "" {
		accountLabel = existing.AccountLabel
	}
	cfgJSON, _ := json.Marshal(cfgMap)
	secJSON, _ := json.Marshal(secMap)
	now := NowRFC3339()
	_, err = s.db.Exec(`UPDATE connectors SET config_json=?, secrets_json=?, account_label=?, status=?, last_error=?, last_tested_at=?, updated_at=? WHERE id=?`,
		string(cfgJSON), string(secJSON), accountLabel, status, lastError, now, now, id)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`UPDATE bots SET config_version = config_version + 1, updated_at = ?`, now)
	return nil
}
