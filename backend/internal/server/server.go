package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/acp"
	"github.com/unrealm-ai/kikobot/backend/internal/channels"
	"github.com/unrealm-ai/kikobot/backend/internal/config"
	"github.com/unrealm-ai/kikobot/backend/internal/connectors"
	"github.com/unrealm-ai/kikobot/backend/internal/modeltest"
	"github.com/unrealm-ai/kikobot/backend/internal/runtime"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
	"github.com/unrealm-ai/kikobot/backend/internal/workspace"
)

type Server struct {
	cfg        *config.Config
	store      *store.Store
	runtime    *runtime.Manager
	connectors *connectors.Service
	acp        *acp.Manager
	channels   *channels.Manager
	mux        *http.ServeMux
}

func New(cfg *config.Config, st *store.Store, rt *runtime.Manager, connSvc *connectors.Service, acpMgr *acp.Manager, chMgr *channels.Manager) *Server {
	s := &Server{
		cfg:        cfg,
		store:      st,
		runtime:    rt,
		connectors: connSvc,
		acp:        acpMgr,
		channels:   chMgr,
		mux:        http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) Handler() http.Handler {
	return withCORS(s.mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://localhost:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// System & global SSE
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/system/status", s.handleSystemStatus)
	s.mux.HandleFunc("GET /api/events/stream", s.handleGlobalStream)

	// Models
	s.mux.HandleFunc("GET /api/models", s.handleListModels)
	s.mux.HandleFunc("POST /api/models", s.handleCreateModel)
	s.mux.HandleFunc("PUT /api/models/{id}", s.handleUpdateModel)
	s.mux.HandleFunc("DELETE /api/models/{id}", s.handleDeleteModel)
	s.mux.HandleFunc("POST /api/models/{id}/default", s.handleSetDefaultModel)
	s.mux.HandleFunc("POST /api/models/test", s.handleTestModel)

	// Skills
	s.mux.HandleFunc("GET /api/skills", s.handleListSkills)
	s.mux.HandleFunc("GET /api/skills/{id}", s.handleGetSkill)
	s.mux.HandleFunc("POST /api/skills", s.handleCreateSkill)
	s.mux.HandleFunc("PUT /api/skills/{id}", s.handleUpdateSkill)
	s.mux.HandleFunc("DELETE /api/skills/{id}", s.handleDeleteSkill)

	// MCP Servers
	s.mux.HandleFunc("GET /api/mcp-servers", s.handleListMCP)
	s.mux.HandleFunc("POST /api/mcp-servers", s.handleCreateMCP)
	s.mux.HandleFunc("PUT /api/mcp-servers/{id}", s.handleUpdateMCP)
	s.mux.HandleFunc("DELETE /api/mcp-servers/{id}", s.handleDeleteMCP)

	// Connectors (Gmail, GitHub, Notion, Linear, Sentry, Atlassian, Slack, Email, Tavily, remote MCP presets)
	s.mux.HandleFunc("GET /api/oauth-apps", s.handleListOAuthApps)
	s.mux.HandleFunc("PUT /api/oauth-apps/{provider}", s.handleSaveOAuthApp)
	s.mux.HandleFunc("GET /api/connectors/catalog", s.handleConnectorCatalog)
	s.mux.HandleFunc("GET /api/connectors/auth-capabilities", s.handleConnectorAuthCapabilities)
	s.mux.HandleFunc("POST /api/connectors/quick-login", s.handleConnectorQuickLogin)
	s.mux.HandleFunc("GET /api/connectors/github-login/{id}", s.handleGetGitHubWebLogin)
	s.mux.HandleFunc("DELETE /api/connectors/github-login/{id}", s.handleCancelGitHubWebLogin)
	s.mux.HandleFunc("GET /api/connectors", s.handleListConnectors)
	s.mux.HandleFunc("POST /api/connectors", s.handleCreateConnector)
	s.mux.HandleFunc("POST /api/connectors/test", s.handleTestDraftConnector)
	s.mux.HandleFunc("GET /api/connectors/oauth/callback", s.handleConnectorOAuthCallback)
	s.mux.HandleFunc("PUT /api/connectors/{id}", s.handleUpdateConnector)
	s.mux.HandleFunc("DELETE /api/connectors/{id}", s.handleDeleteConnector)
	s.mux.HandleFunc("POST /api/connectors/{id}/test", s.handleTestConnector)
	s.mux.HandleFunc("POST /api/connectors/{id}/bots", s.handleSetConnectorBots)
	s.mux.HandleFunc("POST /api/connectors/{id}/oauth/start", s.handleStartConnectorOAuth)

	// Built-in Streamable HTTP MCP bridges for Pi 1.5.2
	s.mux.HandleFunc("/mcp/connectors/{id}", s.handleConnectorMCP)
	s.mux.HandleFunc("/mcp/agents/{bot_id}", s.handleAgentMCP)

	// Worker Agents (ACP: Codex, Claude Code, AGY, WorkBuddy, custom)
	s.mux.HandleFunc("GET /api/agents/presets", s.handleAgentPresets)
	s.mux.HandleFunc("GET /api/agents/detect", s.handleDetectAgents)
	s.mux.HandleFunc("GET /api/agents", s.handleListWorkerAgents)
	s.mux.HandleFunc("POST /api/agents", s.handleCreateWorkerAgent)
	s.mux.HandleFunc("PUT /api/agents/{id}", s.handleUpdateWorkerAgent)
	s.mux.HandleFunc("DELETE /api/agents/{id}", s.handleDeleteWorkerAgent)
	s.mux.HandleFunc("POST /api/agents/{id}/test", s.handleTestWorkerAgent)
	s.mux.HandleFunc("POST /api/agents/test", s.handleTestDraftWorkerAgent)
	s.mux.HandleFunc("GET /api/conversations/{id}/agent-runs", s.handleListConversationAgentRuns)
	s.mux.HandleFunc("POST /api/agent-runs/{id}/cancel", s.handleCancelAgentRun)
	s.mux.HandleFunc("POST /api/agent-runs/{id}/permission", s.handleResolveAgentPermission)

	// IM Channels (Feishu, DingTalk, WeCom AI Bot, Telegram — zero-public-IP outbound connections)
	s.mux.HandleFunc("GET /api/channels/catalog", s.handleChannelCatalog)
	s.mux.HandleFunc("GET /api/channels", s.handleListChannels)
	s.mux.HandleFunc("POST /api/channels", s.handleCreateChannel)
	s.mux.HandleFunc("POST /api/channels/test", s.handleTestDraftChannel)
	s.mux.HandleFunc("PUT /api/channels/{id}", s.handleUpdateChannel)
	s.mux.HandleFunc("DELETE /api/channels/{id}", s.handleDeleteChannel)
	s.mux.HandleFunc("POST /api/channels/{id}/test", s.handleTestChannel)
	s.mux.HandleFunc("POST /api/channels/{id}/reconnect", s.handleReconnectChannel)

	// Bots
	s.mux.HandleFunc("GET /api/bots", s.handleListBots)
	s.mux.HandleFunc("GET /api/bots/{id}", s.handleGetBot)
	s.mux.HandleFunc("POST /api/bots", s.handleCreateBot)
	s.mux.HandleFunc("PUT /api/bots/{id}", s.handleUpdateBot)
	s.mux.HandleFunc("DELETE /api/bots/{id}", s.handleDeleteBot)
	s.mux.HandleFunc("GET /api/bots/{id}/topics", s.handleListBotTopics)
	s.mux.HandleFunc("POST /api/bots/{id}/topics", s.handleCreateBotTopic)

	// Conversations (Direct topics & Group chats)
	s.mux.HandleFunc("GET /api/conversations", s.handleListConversations)
	s.mux.HandleFunc("POST /api/conversations/group", s.handleCreateGroup)
	s.mux.HandleFunc("GET /api/conversations/{id}", s.handleGetConversation)
	s.mux.HandleFunc("PATCH /api/conversations/{id}", s.handleUpdateConversation)
	s.mux.HandleFunc("DELETE /api/conversations/{id}", s.handleDeleteConversation)
	s.mux.HandleFunc("POST /api/conversations/{id}/clear", s.handleClearConversation)
	s.mux.HandleFunc("GET /api/conversations/{id}/messages", s.handleListMessages)
	s.mux.HandleFunc("POST /api/conversations/{id}/messages", s.handleSendMessage)
	s.mux.HandleFunc("POST /api/conversations/{id}/stop", s.handleStopConversation)
	s.mux.HandleFunc("GET /api/conversations/{id}/stream", s.handleConversationStream)

	// Workspace files & attachments
	s.mux.HandleFunc("GET /api/conversations/{id}/files", s.handleListFiles)
	s.mux.HandleFunc("GET /api/conversations/{id}/file", s.handleGetFile)
	s.mux.HandleFunc("POST /api/conversations/{id}/upload", s.handleUploadFile)

	// SPA Static files fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

// ---------- System ----------

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "product": "KikoBot"})
}

func (s *Server) handleSystemStatus(w http.ResponseWriter, _ *http.Request) {
	s.cfg.RefreshRuntime()
	models, _ := s.store.ListModels()
	bots, _ := s.store.ListBots()
	agents, _ := s.store.ListWorkerAgents()
	imChannels, _ := s.store.ListIMChannels()
	onlineChannels := 0
	for _, ch := range imChannels {
		if ch.Status == "connected" {
			onlineChannels++
		}
	}
	var liveACP []acp.LiveSessionInfo
	if s.acp != nil {
		liveACP = s.acp.LiveSessions()
	} else {
		liveACP = []acp.LiveSessionInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"product":                 "KikoBot",
		"version":                 "0.2.0",
		"listen_addr":             s.cfg.ListenAddr,
		"data_dir":                s.cfg.DataDir,
		"db_path":                 s.cfg.DBPath(),
		"node_bin":                s.cfg.NodeBin,
		"node_version":            s.cfg.NodeVersion,
		"node_ok":                 s.cfg.NodeOK,
		"node_note":               s.cfg.NodeNote,
		"pi_entry":                s.cfg.PiEntry,
		"pi_ok":                   s.cfg.PiOK,
		"pi_note":                 s.cfg.PiNote,
		"model_count":             len(models),
		"bot_count":               len(bots),
		"worker_agent_count":      len(agents),
		"im_channel_count":        len(imChannels),
		"online_im_channel_count": onlineChannels,
		"live_pis":                s.runtime.LivePiList(),
		"live_acp_sessions":       liveACP,
	})
}

func (s *Server) handleGlobalStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.runtime.Bus().SubscribeGlobal()
	defer unsub()

	_, _ = fmt.Fprintf(w, "event: ready\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case evt := <-ch:
			raw, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, raw)
			flusher.Flush()
		}
	}
}

// ---------- Models ----------

func (s *Server) handleListModels(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListModels()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateModel(w http.ResponseWriter, r *http.Request) {
	var in store.ModelInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m, err := s.store.CreateModel(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) handleUpdateModel(w http.ResponseWriter, r *http.Request) {
	var in store.ModelInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m, err := s.store.UpdateModel(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleDeleteModel(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteModel(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetDefaultModel(w http.ResponseWriter, r *http.Request) {
	m, err := s.store.SetDefaultModel(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleTestModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Protocol string `json:"protocol"`
		BaseURL  string `json:"base_url"`
		ModelID  string `json:"model_id"`
		APIKey   string `json:"api_key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req := modeltest.ProbeRequest{
		Protocol: body.Protocol,
		BaseURL:  body.BaseURL,
		ModelID:  body.ModelID,
		APIKey:   strings.TrimSpace(body.APIKey),
	}
	if body.ID != "" {
		existing, err := s.store.GetModel(body.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if req.Protocol == "" {
			req.Protocol = existing.Protocol
		}
		if req.BaseURL == "" {
			req.BaseURL = existing.BaseURL
		}
		if req.ModelID == "" {
			req.ModelID = existing.ModelID
		}
		if req.APIKey == "" && strings.TrimRight(req.BaseURL, "/") == strings.TrimRight(existing.BaseURL, "/") {
			req.APIKey = existing.APIKey
		}
	}
	res := modeltest.Probe(r.Context(), req)
	if body.ID != "" {
		status := "error"
		if res.OK {
			status = "ok"
		}
		_ = s.store.RecordModelTest(body.ID, status, res.Message)
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- Skills ----------

func (s *Server) handleListSkills(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListSkills()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetSkill(w http.ResponseWriter, r *http.Request) {
	sk, err := s.store.GetSkill(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sk)
}

func (s *Server) handleCreateSkill(w http.ResponseWriter, r *http.Request) {
	var in store.SkillInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sk, err := s.store.CreateSkill(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sk)
}

func (s *Server) handleUpdateSkill(w http.ResponseWriter, r *http.Request) {
	var in store.SkillInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sk, err := s.store.UpdateSkill(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sk)
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSkill(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- MCP Servers ----------

func (s *Server) handleListMCP(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListMCPServers()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateMCP(w http.ResponseWriter, r *http.Request) {
	var in store.MCPServerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	srv, err := s.store.CreateMCPServer(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, srv)
}

func (s *Server) handleUpdateMCP(w http.ResponseWriter, r *http.Request) {
	var in store.MCPServerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	srv, err := s.store.UpdateMCPServer(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

func (s *Server) handleDeleteMCP(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteMCPServer(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Connectors ----------

func (s *Server) handleConnectorCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": connectors.Catalog()})
}

func (s *Server) handleListConnectors(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListConnectors()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateConnector(w http.ResponseWriter, r *http.Request) {
	var in store.ConnectorInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := s.store.CreateConnector(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleUpdateConnector(w http.ResponseWriter, r *http.Request) {
	var in store.ConnectorInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := s.store.UpdateConnector(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteConnector(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteConnector(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetConnectorBots(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BotIDs []string `json:"bot_ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := s.store.SetConnectorBots(id, body.BotIDs); err != nil {
		writeStoreError(w, err)
		return
	}
	c, err := s.store.GetConnector(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleTestConnector(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.GetConnector(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	res := s.connectors.Test(r.Context(), c)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestDraftConnector(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string            `json:"id"`
		Provider string            `json:"provider"`
		Name     string            `json:"name"`
		AuthMode string            `json:"auth_mode"`
		Config   map[string]string `json:"config"`
		Secrets  map[string]string `json:"secrets"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c := store.Connector{
		ID:       body.ID,
		Provider: strings.ToLower(strings.TrimSpace(body.Provider)),
		Name:     body.Name,
		AuthMode: strings.ToLower(strings.TrimSpace(body.AuthMode)),
		Config:   map[string]string{},
		Secrets:  map[string]string{},
	}
	if body.ID != "" {
		if existing, err := s.store.GetConnector(body.ID); err == nil {
			for k, v := range existing.Config {
				c.Config[k] = v
			}
			for k, v := range existing.Secrets {
				c.Secrets[k] = v
			}
			if c.Provider == "" {
				c.Provider = existing.Provider
			}
			if c.AuthMode == "" {
				c.AuthMode = existing.AuthMode
			}
		}
	}
	for k, v := range body.Config {
		c.Config[k] = strings.TrimSpace(v)
	}
	for k, v := range body.Secrets {
		if strings.TrimSpace(v) != "" {
			c.Secrets[k] = strings.TrimSpace(v)
		}
	}
	res := s.connectors.Test(r.Context(), c)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) requestOrigin(r *http.Request) string {
	origin := "http://" + s.cfg.ListenAddr
	if r.Host != "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		origin = scheme + "://" + r.Host
	}
	return origin
}

func (s *Server) handleListOAuthApps(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListOAuthApps()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleSaveOAuthApp(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		ClearSecret  bool   `json:"clear_secret"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := s.store.SaveOAuthApp(r.PathValue("provider"), body.ClientID, body.ClientSecret, body.ClearSecret)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleConnectorAuthCapabilities(w http.ResponseWriter, r *http.Request) {
	apps, _ := s.store.ListOAuthApps()
	ghStatus := s.connectors.DetectGitHubCLI(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"oauth_apps":   apps,
		"gh_cli":       ghStatus,
		"callback_url": s.requestOrigin(r) + "/api/connectors/oauth/callback",
	})
}

// handleConnectorQuickLogin provides a true 1-click login entry for any connector:
// - Notion/Linear/Sentry/Atlassian: RFC 7591 DCR + PKCE -> returns browser OAuth URL immediately
// - GitHub: uses configured GitHub OAuth app, or falls back to zero-config official `gh` web login
// - Gmail/Slack: uses configured Google/Slack OAuth app, or tells UI to prompt 1-time app setup
// - Exa/Stock (none): creates and connects immediately!
func (s *Server) handleConnectorQuickLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConnectorID string   `json:"connector_id"`
		Provider    string   `json:"provider"`
		Name        string   `json:"name"`
		BotIDs      []string `json:"bot_ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	var conn store.Connector
	var err error
	if body.ConnectorID != "" {
		conn, err = s.store.GetConnector(body.ConnectorID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		provider = conn.Provider
	}
	meta, ok := connectors.FindProvider(provider)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("未知连接器: %s", provider))
		return
	}

	// Check if a product-level OAuth App is needed BEFORE creating a dangling connector record.
	if meta.LoginStyle == "oauth_app" {
		app, _ := s.store.GetOAuthApp(meta.OAuthAppProvider)
		hasPerConn := conn.ID != "" && conn.Config["client_id"] != "" && conn.Secrets["client_secret"] != ""
		if !app.Configured && !hasPerConn {
			writeJSON(w, http.StatusOK, map[string]any{
				"kind":               "needs_oauth_app",
				"oauth_app_provider": meta.OAuthAppProvider,
				"callback_url":       s.requestOrigin(r) + "/api/connectors/oauth/callback",
				"message":            fmt.Sprintf("首次启用 %s 一键登录，需先配置一次 %s OAuth 应用凭据", meta.Name, strings.ToUpper(meta.OAuthAppProvider)),
			})
			return
		}
	}

	// Create connector record on first click (auto-authorizing Kiko by default).
	createdNew := false
	if conn.ID == "" {
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = meta.Name
		}
		authMode := "oauth"
		if meta.LoginStyle == "none" {
			authMode = "none"
		}
		conn, err = s.store.CreateConnector(store.ConnectorInput{
			Provider: provider,
			Name:     name,
			AuthMode: authMode,
			BotIDs:   body.BotIDs,
		})
		if err != nil {
			writeStoreError(w, err)
			return
		}
		createdNew = true
	}

	cleanupIfNew := func() {
		if createdNew && conn.ID != "" {
			_ = s.store.DeleteConnector(conn.ID)
		}
	}

	switch meta.LoginStyle {
	case "none":
		res := s.connectors.Test(r.Context(), conn)
		conn, _ = s.store.GetConnector(conn.ID)
		s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":      "connected",
			"connector": conn,
			"test":      res,
		})
		return

	case "one_click_dcr", "oauth_app":
		authURL, authErr := s.connectors.StartOAuth(r.Context(), conn, s.requestOrigin(r))
		if authErr != nil {
			cleanupIfNew()
			writeError(w, http.StatusBadRequest, authErr.Error())
			return
		}
		s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":      "oauth_url",
			"connector": conn,
			"auth_url":  authURL,
		})
		return

	case "github_web":
		// If global GitHub OAuth app is configured, prefer direct 1-click browser OAuth popup!
		if app, _ := s.store.GetOAuthApp("github"); app.Configured {
			authURL, authErr := s.connectors.StartOAuth(r.Context(), conn, s.requestOrigin(r))
			if authErr == nil {
				s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
				writeJSON(w, http.StatusOK, map[string]any{
					"kind":      "oauth_url",
					"connector": conn,
					"auth_url":  authURL,
				})
				return
			}
		}
		// Otherwise use zero-config official GitHub web device login (`gh` CLI)!
		sess, loginErr := s.connectors.StartGitHubWebLogin(r.Context(), conn.ID, func() {
			s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
		})
		if loginErr != nil {
			cleanupIfNew()
			writeError(w, http.StatusBadRequest, loginErr.Error())
			return
		}
		conn, _ = s.store.GetConnector(conn.ID)
		s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":      "github_device",
			"connector": conn,
			"login":     sess,
		})
		return

	default:
		cleanupIfNew()
		writeJSON(w, http.StatusOK, map[string]any{
			"kind": "manual",
		})
	}
}

func (s *Server) handleGetGitHubWebLogin(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.connectors.GetGitHubWebLogin(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "登录会话不存在或已过期")
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleCancelGitHubWebLogin(w http.ResponseWriter, r *http.Request) {
	s.connectors.CancelGitHubWebLogin(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStartConnectorOAuth(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.GetConnector(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	authURL, err := s.connectors.StartOAuth(r.Context(), c, s.requestOrigin(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"auth_url": authURL})
}

func (s *Server) handleConnectorOAuthCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		desc := r.URL.Query().Get("error_description")
		renderOAuthResultHTML(w, false, fmt.Sprintf("授权未完成：%s %s", errParam, desc), "")
		return
	}
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	if state == "" || code == "" {
		renderOAuthResultHTML(w, false, "缺少 state 或 code 参数", "")
		return
	}
	c, err := s.connectors.CompleteOAuth(r.Context(), state, code)
	if err != nil {
		renderOAuthResultHTML(w, false, "OAuth 授权失败："+err.Error(), "")
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	renderOAuthResultHTML(w, true, fmt.Sprintf("已成功连接 %s（%s）！可以关闭此窗口返回 KikoBot。", c.Name, c.AccountLabel), c.ID)
}

func renderOAuthResultHTML(w http.ResponseWriter, ok bool, msg, connID string) {
	statusText := "授权成功"
	color := "#059669"
	if !ok {
		statusText = "授权失败"
		color = "#DC2626"
	}
	payload, _ := json.Marshal(map[string]any{"type": "kikobot-oauth-done", "ok": ok, "message": msg, "connector_id": connID})
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>KikoBot OAuth</title>
<style>body{font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#F7F6F3;color:#1C1917;display:flex;align-items:center;justify-content:center;height:100vh;margin:0}
.card{background:#fff;border:1px solid #E5E2DA;border-radius:14px;padding:28px 32px;max-width:440px;text-align:center;box-shadow:0 4px 16px rgba(0,0,0,.06)}
h2{margin:0 0 10px;color:%s}p{color:#57534E;line-height:1.6;font-size:14px}a{display:inline-block;margin-top:16px;padding:8px 18px;border-radius:8px;background:#2563EB;color:#fff;text-decoration:none;font-size:14px}</style></head>
<body><div class="card"><h2>%s</h2><p>%s</p><a href="/">返回 KikoBot</a></div>
<script>try{if(window.opener){window.opener.postMessage(%s,"*");setTimeout(function(){window.close();},1200);}}catch(e){}</script></body></html>`,
		color, html.EscapeString(statusText), html.EscapeString(msg), string(payload))
}

func (s *Server) handleConnectorMCP(w http.ResponseWriter, r *http.Request) {
	if s.connectors == nil {
		http.Error(w, "connector service unavailable", http.StatusServiceUnavailable)
		return
	}
	s.connectors.ServeMCP(w, r)
}

// ---------- Worker Agents (ACP) ----------

func (s *Server) handleAgentMCP(w http.ResponseWriter, r *http.Request) {
	if s.acp == nil {
		http.Error(w, "acp manager unavailable", http.StatusServiceUnavailable)
		return
	}
	s.acp.ServeMCP(w, r)
}

func (s *Server) handleAgentPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": acp.Presets()})
}

func (s *Server) handleDetectAgents(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": acp.DetectLocal(s.cfg.DataDir, s.cfg.NodeBin)})
}

func (s *Server) handleListWorkerAgents(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListWorkerAgents()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateWorkerAgent(w http.ResponseWriter, r *http.Request) {
	var in store.WorkerAgentInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.store.CreateWorkerAgent(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "agents.changed"})
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateWorkerAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.WorkerAgentInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.store.UpdateWorkerAgent(id, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.acp != nil {
		s.acp.CloseAgentSessions(id)
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "agents.changed"})
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteWorkerAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.acp != nil {
		s.acp.CloseAgentSessions(id)
	}
	if err := s.store.DeleteWorkerAgent(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "agents.changed"})
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestWorkerAgent(w http.ResponseWriter, r *http.Request) {
	if s.acp == nil {
		writeError(w, http.StatusServiceUnavailable, "ACP 服务未启用")
		return
	}
	ag, err := s.store.GetWorkerAgent(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	res := s.acp.TestAgent(r.Context(), ag)
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "agents.changed"})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestDraftWorkerAgent(w http.ResponseWriter, r *http.Request) {
	if s.acp == nil {
		writeError(w, http.StatusServiceUnavailable, "ACP 服务未启用")
		return
	}
	var body struct {
		ID      string            `json:"id"`
		Preset  string            `json:"preset"`
		Name    string            `json:"name"`
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mergedEnv := map[string]string{}
	if body.ID != "" {
		if existing, err := s.store.GetWorkerAgent(body.ID); err == nil {
			for k, v := range existing.Env {
				mergedEnv[k] = v
			}
		}
	}
	for k, v := range body.Env {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" && !strings.Contains(v, "••••") {
			mergedEnv[k] = v
		}
	}
	ag := store.WorkerAgent{
		ID:      body.ID,
		Preset:  body.Preset,
		Name:    body.Name,
		Command: body.Command,
		Args:    body.Args,
		Env:     mergedEnv,
	}
	res := s.acp.TestAgent(r.Context(), ag)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListConversationAgentRuns(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	if _, err := s.store.GetConversation(convID); err != nil {
		writeStoreError(w, err)
		return
	}
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	items, err := s.store.ListAgentRunsByConversation(convID, limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCancelAgentRun(w http.ResponseWriter, r *http.Request) {
	if s.acp == nil {
		writeError(w, http.StatusServiceUnavailable, "ACP 服务未启用")
		return
	}
	ok := s.acp.CancelRun(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": ok})
}

func (s *Server) handleResolveAgentPermission(w http.ResponseWriter, r *http.Request) {
	if s.acp == nil {
		writeError(w, http.StatusServiceUnavailable, "ACP 服务未启用")
		return
	}
	var body struct {
		RequestID string `json:"request_id"`
		OptionID  string `json:"option_id"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.acp.ResolvePermission(r.PathValue("id"), body.RequestID, body.OptionID, body.Cancelled); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- IM Channels ----------

func (s *Server) handleChannelCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": channels.Catalog()})
}

func (s *Server) handleListChannels(w http.ResponseWriter, _ *http.Request) {
	items, err := s.store.ListIMChannels()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var in store.IMChannelInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := channels.ValidateChannelInput(in.Platform, in.Config, in.Secrets, nil); err != nil {
		writeStoreError(w, err)
		return
	}
	ch, err := s.store.CreateIMChannel(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.channels != nil {
		s.channels.SyncChannel(ch.ID)
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "channels.changed", Payload: map[string]any{"channel_id": ch.ID}})
	writeJSON(w, http.StatusCreated, ch)
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.store.GetIMChannel(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var in store.IMChannelInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Platform) == "" {
		in.Platform = existing.Platform
	}
	cfgForValidation := in.Config
	if cfgForValidation == nil {
		cfgForValidation = existing.Config
	}
	if err := channels.ValidateChannelInput(in.Platform, cfgForValidation, in.Secrets, existing.Secrets); err != nil {
		writeStoreError(w, err)
		return
	}
	ch, err := s.store.UpdateIMChannel(id, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.channels != nil {
		s.channels.SyncChannel(ch.ID)
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "channels.changed", Payload: map[string]any{"channel_id": ch.ID}})
	writeJSON(w, http.StatusOK, ch)
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.channels != nil {
		s.channels.StopChannel(id)
	}
	if err := s.store.DeleteIMChannel(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "channels.changed", Payload: map[string]any{"channel_id": id}})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	if s.channels == nil {
		writeError(w, http.StatusServiceUnavailable, "IM 渠道服务未启用")
		return
	}
	ch, err := s.store.GetIMChannel(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	res := s.channels.Test(r.Context(), ch)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestDraftChannel(w http.ResponseWriter, r *http.Request) {
	if s.channels == nil {
		writeError(w, http.StatusServiceUnavailable, "IM 渠道服务未启用")
		return
	}
	var body struct {
		ID       string            `json:"id"`
		Platform string            `json:"platform"`
		Name     string            `json:"name"`
		Config   map[string]string `json:"config"`
		Secrets  map[string]string `json:"secrets"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mergedSecrets := map[string]string{}
	if body.ID != "" {
		if existing, err := s.store.GetIMChannel(body.ID); err == nil {
			for k, v := range existing.Secrets {
				mergedSecrets[k] = v
			}
		}
	}
	for k, v := range body.Secrets {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" && !strings.Contains(v, "••••") {
			mergedSecrets[k] = strings.TrimSpace(v)
		}
	}
	ch := store.IMChannel{
		ID:       body.ID,
		Platform: strings.ToLower(strings.TrimSpace(body.Platform)),
		Name:     body.Name,
		Config:   body.Config,
		Secrets:  mergedSecrets,
	}
	res := s.channels.Test(r.Context(), ch)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReconnectChannel(w http.ResponseWriter, r *http.Request) {
	if s.channels == nil {
		writeError(w, http.StatusServiceUnavailable, "IM 渠道服务未启用")
		return
	}
	id := r.PathValue("id")
	ch, err := s.store.GetIMChannel(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !ch.Enabled {
		enabled := true
		_, _ = s.store.UpdateIMChannel(id, store.IMChannelInput{
			Name:        ch.Name,
			BotID:       ch.BotID,
			TriggerMode: ch.TriggerMode,
			Config:      ch.Config,
			Secrets:     ch.Secrets,
			Enabled:     &enabled,
		})
	}
	s.channels.SyncChannel(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- Bots ----------

func (s *Server) attachBotRuntime(b *store.Bot) {
	st := s.runtime.BotStatus(b.ID)
	b.Busy = st.Busy
	b.PiRunning = st.PiRunning
	b.ActiveTool = st.ActiveTool
}

func (s *Server) handleListBots(w http.ResponseWriter, _ *http.Request) {
	bots, err := s.store.ListBots()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	for i := range bots {
		s.attachBotRuntime(&bots[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": bots})
}

func (s *Server) handleGetBot(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.GetBot(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.attachBotRuntime(&b)
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleCreateBot(w http.ResponseWriter, r *http.Request) {
	var in store.BotInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.CreateBot(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.attachBotRuntime(&b)
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) handleUpdateBot(w http.ResponseWriter, r *http.Request) {
	var in store.BotInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.UpdateBot(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.attachBotRuntime(&b)
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleDeleteBot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.runtime.CloseBotWorkers(id)
	if err := s.store.DeleteBot(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "bots.changed"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListBotTopics(w http.ResponseWriter, r *http.Request) {
	topics, err := s.store.ListBotTopics(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": topics})
}

func (s *Server) handleCreateBotTopic(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	_ = decodeJSON(r, &body)
	conv, err := s.store.CreateDirectTopic(r.PathValue("id"), body.Title)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, conv)
}

// ---------- Conversations & Messages ----------

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	items, err := s.store.ListConversations(kind)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	for i := range items {
		for j := range items[i].Members {
			s.attachBotRuntime(&items[i].Members[j])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var in store.GroupInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	conv, err := s.store.CreateGroupConversation(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "conversation.updated", ConversationID: conv.ID})
	writeJSON(w, http.StatusCreated, conv)
}

func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	conv, err := s.store.GetConversation(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	for i := range conv.Members {
		s.attachBotRuntime(&conv.Members[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": conv,
		"busy":         s.runtime.ConversationBusy(conv.ID),
	})
}

func (s *Server) handleUpdateConversation(w http.ResponseWriter, r *http.Request) {
	var in store.ConversationUpdateInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	conv, err := s.store.UpdateConversation(r.PathValue("id"), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "conversation.updated", ConversationID: conv.ID})
	writeJSON(w, http.StatusOK, conv)
}

func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.runtime.CloseConversationWorkers(id)
	if err := s.store.DeleteConversation(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().PublishGlobal(runtime.Event{Type: "conversation.updated", ConversationID: id})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearConversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.runtime.CloseConversationWorkers(id)
	if _, err := s.store.ClearConversation(id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.runtime.Bus().Publish(id, runtime.Event{Type: "conversation.cleared"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	convID := r.PathValue("id")
	if _, err := s.store.GetConversation(convID); err != nil {
		writeStoreError(w, err)
		return
	}
	msgs, err := s.store.ListMessages(convID, limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": msgs,
		"busy":  s.runtime.ConversationBusy(convID),
	})
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text        string             `json:"text"`
		Attachments []store.Attachment `json:"attachments"`
		Mentions    []string           `json:"mentions"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.runtime.SendUserMessage(r.Context(), r.PathValue("id"), body.Text, body.Attachments, body.Mentions)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleStopConversation(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	s.runtime.StopConversation(convID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleConversationStream(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	if _, err := s.store.GetConversation(convID); err != nil {
		writeStoreError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.runtime.Bus().Subscribe(convID)
	defer unsub()

	readyPayload, _ := json.Marshal(map[string]any{
		"conversation_id": convID,
		"busy":            s.runtime.ConversationBusy(convID),
	})
	_, _ = fmt.Fprintf(w, "event: ready\ndata: %s\n\n", readyPayload)
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case evt := <-ch:
			raw, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, raw)
			flusher.Flush()
		}
	}
}

// ---------- Workspace Files ----------

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	conv, err := s.store.GetConversation(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	rel := r.URL.Query().Get("path")
	items, err := workspace.ListDir(conv.EffectiveWorkDir, rel)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"work_dir": conv.EffectiveWorkDir,
		"path":     rel,
		"items":    items,
	})
}

func (s *Server) handleGetFile(w http.ResponseWriter, r *http.Request) {
	conv, err := s.store.GetConversation(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	rel := r.URL.Query().Get("path")
	if r.URL.Query().Get("raw") == "1" {
		fullPath, _, resolveErr := workspace.ResolveSafePath(conv.EffectiveWorkDir, rel)
		if resolveErr != nil {
			writeWorkspaceError(w, resolveErr)
			return
		}
		http.ServeFile(w, r, fullPath)
		return
	}
	preview, err := workspace.ReadPreview(conv.EffectiveWorkDir, rel)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	conv, err := s.store.GetConversation(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, workspace.MaxUploadBytes+1024*1024)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	defer func() { _ = file.Close() }()

	relPath, safeName, mimeType, size, isImage, err := workspace.SaveUpload(conv.EffectiveWorkDir, header.Filename, file)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, store.Attachment{
		Name:    safeName,
		Path:    relPath,
		Size:    size,
		Mime:    mimeType,
		IsImage: isImage,
	})
}

// ---------- SPA Static Assets ----------

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "API endpoint not found")
		return
	}
	dist := s.cfg.WebDistDir
	if dist == "" {
		writeError(w, http.StatusServiceUnavailable, "前端静态资源尚未构建，请运行 npm run build 或 ./start.sh")
		return
	}
	indexPath := filepath.Join(dist, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		writeError(w, http.StatusServiceUnavailable, "前端静态资源未找到（web/dist/index.html），请运行 npm run build 或开发模式 npm run dev")
		return
	}

	cleaned := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if cleaned != "." && cleaned != "" && !strings.HasPrefix(cleaned, "..") {
		candidate := filepath.Join(dist, cleaned)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			http.ServeFile(w, r, candidate)
			return
		}
	}
	http.ServeFile(w, r, indexPath)
}

// ---------- JSON Helpers ----------

func decodeJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("无效的 JSON 请求体: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeWorkspaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrOutsideRoot):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, workspace.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, workspace.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}
