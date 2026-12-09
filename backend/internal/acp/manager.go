package acp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type TestResult struct {
	OK              bool   `json:"ok"`
	LatencyMs       int64  `json:"latency_ms"`
	ProtocolVersion int    `json:"protocol_version,omitempty"`
	AgentName       string `json:"agent_name,omitempty"`
	AgentVersion    string `json:"agent_version,omitempty"`
	Message         string `json:"message"`
}

type LiveSessionInfo struct {
	Key            string `json:"key"`
	ConversationID string `json:"conversation_id"`
	BotID          string `json:"bot_id"`
	AgentID        string `json:"agent_id"`
	AgentName      string `json:"agent_name"`
	AgentPreset    string `json:"agent_preset"`
	ACPSessionID   string `json:"acp_session_id"`
	WorkDir        string `json:"work_dir"`
	Busy           bool   `json:"busy"`
	IdleSeconds    int64  `json:"idle_seconds"`
}

type DispatchRequest struct {
	ConversationID string
	MessageID      string
	BotID          string
	AgentID        string
	Task           string
	WorkDir        string
	ReuseSession   bool
	TimeoutSec     int
}

type DispatchResult struct {
	RunID      string `json:"run_id"`
	AgentID    string `json:"agent_id"`
	AgentName  string `json:"agent_name"`
	Status     string `json:"status"`
	Output     string `json:"output"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	StopReason string `json:"stop_reason,omitempty"`
}

type pooledSession struct {
	mu           sync.Mutex
	key          string
	convID       string
	botID        string
	agentID      string
	agentName    string
	agentPreset  string
	agentUpdated string
	workDir      string
	client       *Client
	acpSessionID string
	busy         bool
	lastUsed     time.Time
}

type activeRun struct {
	mu           sync.Mutex
	runID        string
	convID       string
	botID        string
	session      *pooledSession
	acpSessionID string
	cancel       context.CancelFunc
	permMu       sync.Mutex
	pendingPerms map[string]chan PermissionOutcome
}

// Manager coordinates ACP subprocesses, warm session pooling, permission gating,
// live SSE streaming, and the built-in Agent Dispatch MCP bridge for Pi bots.
type Manager struct {
	store         *store.Store
	dataDir       string
	nodeBin       string
	listenAddr    string
	idleTimeout   time.Duration
	internalToken string

	mu       sync.Mutex
	sessions map[string]*pooledSession
	runs     map[string]*activeRun

	hookMu       sync.RWMutex
	onEvent      func(convID, botID, eventType string, payload any)
	turnResolver func(convID, botID string) (messageID, workDir string)
	botToolHook  func(convID, botID, label string)

	stopCh chan struct{}
	wg     sync.WaitGroup
}

func NewManager(st *store.Store, dataDir, nodeBin, listenAddr string, idleTimeout time.Duration) *Manager {
	if idleTimeout <= 0 {
		idleTimeout = 10 * time.Minute
	}
	var tok [24]byte
	_, _ = rand.Read(tok[:])
	m := &Manager{
		store:         st,
		dataDir:       dataDir,
		nodeBin:       nodeBin,
		listenAddr:    listenAddr,
		idleTimeout:   idleTimeout,
		internalToken: hex.EncodeToString(tok[:]),
		sessions:      map[string]*pooledSession{},
		runs:          map[string]*activeRun{},
		stopCh:        make(chan struct{}),
	}
	m.wg.Add(1)
	go m.reapLoop()
	return m
}

func (m *Manager) SetListenAddr(addr string) {
	m.mu.Lock()
	m.listenAddr = addr
	m.mu.Unlock()
}

func (m *Manager) InternalToken() string {
	return m.internalToken
}

func (m *Manager) SetHooks(
	onEvent func(convID, botID, eventType string, payload any),
	turnResolver func(convID, botID string) (messageID, workDir string),
	botToolHook func(convID, botID, label string),
) {
	m.hookMu.Lock()
	m.onEvent = onEvent
	m.turnResolver = turnResolver
	m.botToolHook = botToolHook
	m.hookMu.Unlock()
}

func (m *Manager) emit(convID, botID, eventType string, payload any) {
	m.hookMu.RLock()
	fn := m.onEvent
	m.hookMu.RUnlock()
	if fn != nil {
		fn(convID, botID, eventType, payload)
	}
}

func (m *Manager) setBotActiveLabel(convID, botID, label string) {
	m.hookMu.RLock()
	fn := m.botToolHook
	m.hookMu.RUnlock()
	if fn != nil {
		fn(convID, botID, label)
	}
}

func (m *Manager) resolveTurn(convID, botID string) (string, string) {
	m.hookMu.RLock()
	fn := m.turnResolver
	m.hookMu.RUnlock()
	if fn != nil {
		return fn(convID, botID)
	}
	return "", ""
}

func (m *Manager) Shutdown() {
	close(m.stopCh)
	m.wg.Wait()

	m.mu.Lock()
	runs := make([]*activeRun, 0, len(m.runs))
	for _, r := range m.runs {
		runs = append(runs, r)
	}
	sessions := make([]*pooledSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.runs = map[string]*activeRun{}
	m.sessions = map[string]*pooledSession{}
	m.mu.Unlock()

	for _, r := range runs {
		r.abort()
	}
	for _, s := range sessions {
		s.closeClient()
	}
}

func (m *Manager) reapLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.reapIdle()
		}
	}
}

func (m *Manager) reapIdle() {
	now := time.Now()
	m.mu.Lock()
	cands := make([]*pooledSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		cands = append(cands, s)
	}
	m.mu.Unlock()

	for _, s := range cands {
		s.mu.Lock()
		stale := !s.busy && s.client != nil && now.Sub(s.lastUsed) > m.idleTimeout
		var cli *Client
		if stale {
			cli = s.client
			s.client = nil
			s.acpSessionID = ""
		}
		s.mu.Unlock()
		if cli != nil {
			_ = cli.Close()
		}
	}
}

func (m *Manager) LiveSessions() []LiveSessionInfo {
	m.mu.Lock()
	cands := make([]*pooledSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		cands = append(cands, s)
	}
	m.mu.Unlock()

	now := time.Now()
	out := []LiveSessionInfo{}
	for _, s := range cands {
		s.mu.Lock()
		if s.client != nil && s.client.Alive() {
			idle := int64(0)
			if !s.busy {
				idle = int64(now.Sub(s.lastUsed).Seconds())
			}
			out = append(out, LiveSessionInfo{
				Key:            s.key,
				ConversationID: s.convID,
				BotID:          s.botID,
				AgentID:        s.agentID,
				AgentName:      s.agentName,
				AgentPreset:    s.agentPreset,
				ACPSessionID:   s.acpSessionID,
				WorkDir:        s.workDir,
				Busy:           s.busy,
				IdleSeconds:    idle,
			})
		}
		s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func (m *Manager) CloseAgentSessions(agentID string) {
	m.mu.Lock()
	var drop []*pooledSession
	for k, s := range m.sessions {
		if s.agentID == agentID {
			drop = append(drop, s)
			delete(m.sessions, k)
		}
	}
	m.mu.Unlock()
	for _, s := range drop {
		s.closeClient()
	}
}

// TestAgent launches a short-lived ACP subprocess to verify the real `initialize` handshake.
func (m *Manager) TestAgent(ctx context.Context, agent store.WorkerAgent) TestResult {
	start := time.Now()
	testCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	home, _ := os.UserHomeDir()
	client, err := StartClient(testCtx, ClientConfig{
		Command: agent.Command,
		Args:    agent.Args,
		Env:     agent.Env,
		WorkDir: home,
		DataDir: m.dataDir,
		NodeBin: m.nodeBin,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		if agent.ID != "" {
			_ = m.store.RecordWorkerAgentStatus(agent.ID, "error", err.Error())
		}
		return TestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   err.Error(),
		}
	}
	defer func() { _ = client.Close() }()

	info := client.InitInfo()
	agentName := agent.Name
	agentVer := ""
	if info.AgentInfo != nil {
		if info.AgentInfo.Title != "" {
			agentName = info.AgentInfo.Title
		} else if info.AgentInfo.Name != "" {
			agentName = info.AgentInfo.Name
		}
		agentVer = info.AgentInfo.Version
	}
	if agent.ID != "" {
		_ = m.store.RecordWorkerAgentStatus(agent.ID, "ready", "")
	}
	msg := fmt.Sprintf("ACP 握手成功（%d ms · 协议 v%d", latency, info.ProtocolVersion)
	if agentName != "" {
		msg += " · " + agentName
		if agentVer != "" {
			msg += " " + agentVer
		}
	}
	msg += "）"
	return TestResult{
		OK:              true,
		LatencyMs:       latency,
		ProtocolVersion: info.ProtocolVersion,
		AgentName:       agentName,
		AgentVersion:    agentVer,
		Message:         msg,
	}
}

// Dispatch runs a single delegated task on an ACP Worker Agent, streaming live progress via SSE
// and persisting the AgentRun record in SQLite.
func (m *Manager) Dispatch(ctx context.Context, req DispatchRequest) (DispatchResult, error) {
	task := strings.TrimSpace(req.Task)
	if task == "" {
		return DispatchResult{}, errors.New("派发给 Agent 的任务描述不能为空")
	}
	agent, err := m.store.GetWorkerAgent(req.AgentID)
	if err != nil {
		return DispatchResult{}, fmt.Errorf("未找到目标 Agent (%s): %w", req.AgentID, err)
	}
	if !agent.Enabled {
		return DispatchResult{}, fmt.Errorf("Agent「%s」当前已停用", agent.Name)
	}

	workDir := strings.TrimSpace(req.WorkDir)
	if workDir == "" {
		_, resolvedDir := m.resolveTurn(req.ConversationID, req.BotID)
		workDir = resolvedDir
	}
	if workDir == "" {
		if bot, botErr := m.store.GetBot(req.BotID); botErr == nil {
			workDir = bot.WorkDir
		}
	}
	if workDir == "" {
		workDir, _ = os.UserHomeDir()
	}
	if abs, absErr := filepath.Abs(workDir); absErr == nil {
		workDir = abs
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return DispatchResult{}, fmt.Errorf("准备任务工作目录失败: %w", err)
	}

	msgID := req.MessageID
	if msgID == "" && req.ConversationID != "" {
		msgID, _ = m.resolveTurn(req.ConversationID, req.BotID)
	}

	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = agent.TimeoutSec
		if timeoutSec <= 0 {
			timeoutSec = 600
		}
	}

	startTime := time.Now()
	run := store.AgentRun{
		ID:             store.NewID("arun"),
		ConversationID: req.ConversationID,
		MessageID:      msgID,
		BotID:          req.BotID,
		AgentID:        agent.ID,
		AgentName:      agent.Name,
		AgentPreset:    agent.Preset,
		Cwd:            workDir,
		TaskPrompt:     task,
		Status:         "running",
		Events:         []store.AgentRunEvent{},
		StartedAt:      startTime.UTC().Format(time.RFC3339Nano),
	}
	if req.ConversationID != "" {
		_ = m.store.CreateAgentRun(&run)
		m.emit(req.ConversationID, req.BotID, "agent.run.started", run)
	}

	m.setBotActiveLabel(req.ConversationID, req.BotID, agent.Name+" 干活中")
	defer m.setBotActiveLabel(req.ConversationID, req.BotID, "")

	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	sess := m.getOrCreateSession(req.ConversationID, req.BotID, agent, workDir)
	ar := &activeRun{
		runID:        run.ID,
		convID:       req.ConversationID,
		botID:        req.BotID,
		session:      sess,
		cancel:       cancel,
		pendingPerms: map[string]chan PermissionOutcome{},
	}
	m.mu.Lock()
	m.runs[run.ID] = ar
	m.mu.Unlock()
	defer func() {
		ar.cancelAllPerms()
		m.mu.Lock()
		delete(m.runs, run.ID)
		m.mu.Unlock()
	}()

	// Lock this pooled session for the duration of the prompt turn.
	sess.mu.Lock()
	if sess.busy {
		sess.mu.Unlock()
		// If the same agent is already busy in this conversation, spawn an ephemeral non-pooled session
		// so parallel calls to the same agent don't deadlock!
		sess = &pooledSession{
			key:         store.NewID("ephemeral"),
			convID:      req.ConversationID,
			botID:       req.BotID,
			agentID:     agent.ID,
			agentName:   agent.Name,
			agentPreset: agent.Preset,
			workDir:     workDir,
			busy:        true,
			lastUsed:    time.Now(),
		}
		defer sess.closeClient()
	} else {
		sess.busy = true
		sess.lastUsed = time.Now()
		sess.mu.Unlock()
		defer func() {
			sess.mu.Lock()
			sess.busy = false
			sess.lastUsed = time.Now()
			sess.mu.Unlock()
		}()
	}

	// Ensure ACP client is running and initialized.
	client, sessionID, err := m.ensureSessionReady(runCtx, sess, agent, workDir, req.ReuseSession)
	if err != nil {
		return m.finalizeRun(&run, startTime, "", "failed", err.Error(), ""), err
	}
	ar.mu.Lock()
	ar.acpSessionID = sessionID
	ar.mu.Unlock()
	run.ACPSessionID = sessionID

	var (
		runMu     sync.Mutex
		outBuf    strings.Builder
		thinkBuf  strings.Builder
		lastFlush = time.Now()
	)

	flushDB := func(force bool) {
		if req.ConversationID == "" {
			return
		}
		if !force && time.Since(lastFlush) < 400*time.Millisecond {
			return
		}
		lastFlush = time.Now()
		run.OutputText = outBuf.String()
		run.ThinkingText = thinkBuf.String()
		run.DurationMs = time.Since(startTime).Milliseconds()
		_ = m.store.UpdateAgentRun(run)
	}

	onUpdate := func(u StreamUpdate) {
		runMu.Lock()
		defer runMu.Unlock()
		switch u.Kind {
		case "text":
			outBuf.WriteString(u.Text)
			run.OutputText = outBuf.String()
			if req.ConversationID != "" {
				m.emit(req.ConversationID, req.BotID, "agent.run.delta", map[string]any{
					"run_id":     run.ID,
					"message_id": run.MessageID,
					"delta":      u.Text,
					"output":     run.OutputText,
					"thinking":   run.ThinkingText,
				})
				flushDB(false)
			}

		case "thought":
			thinkBuf.WriteString(u.Text)
			run.ThinkingText = thinkBuf.String()
			if req.ConversationID != "" {
				m.emit(req.ConversationID, req.BotID, "agent.run.delta", map[string]any{
					"run_id":         run.ID,
					"message_id":     run.MessageID,
					"thinking_delta": u.Text,
					"output":         run.OutputText,
					"thinking":       run.ThinkingText,
				})
				flushDB(false)
			}

		case "tool", "plan":
			evt := store.AgentRunEvent{
				Kind:      u.Kind,
				ID:        u.ToolCallID,
				Title:     u.ToolTitle,
				Status:    normalizeToolStatus(u.ToolStatus),
				Detail:    u.ToolDetail,
				Timestamp: store.NowRFC3339(),
			}
			// Upsert by tool ID when present.
			updated := false
			if evt.ID != "" {
				for i := range run.Events {
					if run.Events[i].ID == evt.ID {
						if evt.Title != "" {
							run.Events[i].Title = evt.Title
						}
						if evt.Status != "" {
							run.Events[i].Status = evt.Status
						}
						if evt.Detail != "" {
							run.Events[i].Detail = evt.Detail
						}
						run.Events[i].Timestamp = evt.Timestamp
						updated = true
						break
					}
				}
			}
			if !updated {
				run.Events = append(run.Events, evt)
				if len(run.Events) > 60 {
					run.Events = run.Events[len(run.Events)-60:]
				}
			}
			if req.ConversationID != "" {
				m.emit(req.ConversationID, req.BotID, "agent.run.tool", map[string]any{
					"run_id":     run.ID,
					"message_id": run.MessageID,
					"event":      evt,
					"events":     run.Events,
				})
				flushDB(true)
			}
		}
	}

	onPermission := func(pCtx context.Context, preq PermissionRequest) PermissionOutcome {
		if shouldAutoApprove(agent.PermissionMode, workDir, preq) {
			return PermissionOutcome{OptionID: pickAllowOption(preq.Options)}
		}
		// Interactive human approval via chat Permission Card!
		permReqID := store.NewID("perm")
		ch := make(chan PermissionOutcome, 1)
		ar.permMu.Lock()
		ar.pendingPerms[permReqID] = ch
		ar.permMu.Unlock()
		defer func() {
			ar.permMu.Lock()
			delete(ar.pendingPerms, permReqID)
			ar.permMu.Unlock()
		}()

		runMu.Lock()
		run.Status = "waiting_permission"
		permEvt := store.AgentRunEvent{
			Kind:      "permission",
			ID:        permReqID,
			Title:     preq.Title,
			Status:    "pending",
			Detail:    preq.Detail,
			Timestamp: store.NowRFC3339(),
		}
		run.Events = append(run.Events, permEvt)
		if req.ConversationID != "" {
			_ = m.store.UpdateAgentRun(run)
			m.emit(req.ConversationID, req.BotID, "agent.run.permission", map[string]any{
				"run_id":          run.ID,
				"request_id":      permReqID,
				"conversation_id": run.ConversationID,
				"message_id":      run.MessageID,
				"agent_id":        agent.ID,
				"agent_name":      agent.Name,
				"title":           preq.Title,
				"kind":            preq.Kind,
				"detail":          preq.Detail,
				"locations":       preq.Locations,
				"options":         preq.Options,
			})
		}
		runMu.Unlock()

		var decision PermissionOutcome
		select {
		case decision = <-ch:
		case <-runCtx.Done():
			decision = PermissionOutcome{Cancelled: true}
		case <-pCtx.Done():
			decision = PermissionOutcome{Cancelled: true}
		}

		runMu.Lock()
		if run.Status == "waiting_permission" {
			run.Status = "running"
		}
		for i := range run.Events {
			if run.Events[i].ID == permReqID {
				if decision.Cancelled {
					run.Events[i].Status = "failed"
				} else {
					run.Events[i].Status = "completed"
				}
				break
			}
		}
		if req.ConversationID != "" {
			_ = m.store.UpdateAgentRun(run)
			m.emit(req.ConversationID, req.BotID, "agent.run.permission_resolved", map[string]any{
				"run_id":     run.ID,
				"request_id": permReqID,
				"cancelled":  decision.Cancelled,
				"option_id":  decision.OptionID,
				"events":     run.Events,
			})
		}
		runMu.Unlock()
		return decision
	}

	client.SetHandlers(onUpdate, onPermission)
	defer client.SetHandlers(nil, nil)

	// Watch for cancellation so we send ACP `session/cancel` promptly.
	cancelDone := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			_ = client.Cancel(sessionID)
		case <-cancelDone:
		}
	}()

	stopReason, promptErr := client.Prompt(runCtx, sessionID, task)
	close(cancelDone)

	runMu.Lock()
	finalOutput := strings.TrimSpace(outBuf.String())
	run.OutputText = finalOutput
	run.ThinkingText = thinkBuf.String()
	runMu.Unlock()

	if promptErr != nil {
		if errors.Is(promptErr, context.Canceled) || errors.Is(runCtx.Err(), context.Canceled) {
			return m.finalizeRun(&run, startTime, finalOutput, "cancelled", "任务已取消", "cancelled"), nil
		}
		if errors.Is(promptErr, context.DeadlineExceeded) || errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return m.finalizeRun(&run, startTime, finalOutput, "failed", "任务执行超时", "timeout"), promptErr
		}
		if !client.Alive() {
			sess.closeClient()
		}
		return m.finalizeRun(&run, startTime, finalOutput, "failed", promptErr.Error(), ""), promptErr
	}
	if stopReason == "cancelled" {
		return m.finalizeRun(&run, startTime, finalOutput, "cancelled", "任务已取消", stopReason), nil
	}
	return m.finalizeRun(&run, startTime, finalOutput, "completed", "", stopReason), nil
}

func (m *Manager) finalizeRun(run *store.AgentRun, start time.Time, output, status, errText, stopReason string) DispatchResult {
	run.Status = status
	run.OutputText = output
	run.ErrorText = errText
	run.DurationMs = time.Since(start).Milliseconds()
	run.FinishedAt = store.NowRFC3339()
	if run.ConversationID != "" {
		_ = m.store.UpdateAgentRun(*run)
		m.emit(run.ConversationID, run.BotID, "agent.run.completed", *run)
	}
	return DispatchResult{
		RunID:      run.ID,
		AgentID:    run.AgentID,
		AgentName:  run.AgentName,
		Status:     status,
		Output:     output,
		Error:      errText,
		DurationMs: run.DurationMs,
		StopReason: stopReason,
	}
}

// DispatchParallel runs up to 4 independent worker agent tasks concurrently.
func (m *Manager) DispatchParallel(ctx context.Context, reqs []DispatchRequest) []DispatchResult {
	if len(reqs) == 0 {
		return nil
	}
	results := make([]DispatchResult, len(reqs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, req := range reqs {
		wg.Add(1)
		go func(idx int, r DispatchRequest) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := m.Dispatch(ctx, r)
			if err != nil && res.Error == "" {
				res.Status = "failed"
				res.Error = err.Error()
				res.AgentID = r.AgentID
			}
			results[idx] = res
		}(i, req)
	}
	wg.Wait()
	return results
}

func (m *Manager) CancelRun(runID string) bool {
	m.mu.Lock()
	r := m.runs[runID]
	m.mu.Unlock()
	if r == nil {
		return false
	}
	r.abort()
	return true
}

func (m *Manager) CancelConversationRuns(convID string) {
	m.mu.Lock()
	var targets []*activeRun
	for _, r := range m.runs {
		if r.convID == convID {
			targets = append(targets, r)
		}
	}
	m.mu.Unlock()
	for _, r := range targets {
		r.abort()
	}
}

func (m *Manager) ResolvePermission(runID, requestID, optionID string, cancelled bool) error {
	m.mu.Lock()
	r := m.runs[runID]
	m.mu.Unlock()
	if r == nil {
		return store.ErrNotFound
	}
	r.permMu.Lock()
	ch := r.pendingPerms[requestID]
	r.permMu.Unlock()
	if ch == nil {
		return store.ErrNotFound
	}
	select {
	case ch <- PermissionOutcome{OptionID: optionID, Cancelled: cancelled}:
		return nil
	default:
		return errors.New("该权限请求已被处理")
	}
}

func (m *Manager) getOrCreateSession(convID, botID string, agent store.WorkerAgent, workDir string) *pooledSession {
	key := fmt.Sprintf("%s__%s__%s__%s", convID, botID, agent.ID, workDir)
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[key]; ok {
		return s
	}
	s := &pooledSession{
		key:          key,
		convID:       convID,
		botID:        botID,
		agentID:      agent.ID,
		agentName:    agent.Name,
		agentPreset:  agent.Preset,
		agentUpdated: agent.UpdatedAt,
		workDir:      workDir,
		lastUsed:     time.Now(),
	}
	m.sessions[key] = s
	return s
}

func (m *Manager) ensureSessionReady(ctx context.Context, s *pooledSession, agent store.WorkerAgent, workDir string, reuseSession bool) (*Client, string, error) {
	s.mu.Lock()
	needRestart := s.client == nil || !s.client.Alive() || s.agentUpdated != agent.UpdatedAt || s.workDir != workDir
	existing := s.client
	existingSess := s.acpSessionID
	if needRestart {
		s.client = nil
		s.acpSessionID = ""
	}
	s.mu.Unlock()

	if needRestart && existing != nil {
		_ = existing.Close()
		existing = nil
		existingSess = ""
	}

	client := existing
	if client == nil {
		var err error
		client, err = StartClient(ctx, ClientConfig{
			Command: agent.Command,
			Args:    agent.Args,
			Env:     agent.Env,
			WorkDir: workDir,
			DataDir: m.dataDir,
			NodeBin: m.nodeBin,
		})
		if err != nil {
			_ = m.store.RecordWorkerAgentStatus(agent.ID, "error", err.Error())
			return nil, "", err
		}
		_ = m.store.RecordWorkerAgentStatus(agent.ID, "ready", "")
	}

	sessID := existingSess
	if !reuseSession || sessID == "" {
		var err error
		sessID, err = client.NewSession(ctx, workDir)
		if err != nil {
			_ = client.Close()
			return nil, "", fmt.Errorf("创建 ACP 会话失败: %w", err)
		}
	}

	s.mu.Lock()
	s.client = client
	s.acpSessionID = sessID
	s.agentName = agent.Name
	s.agentPreset = agent.Preset
	s.agentUpdated = agent.UpdatedAt
	s.workDir = workDir
	s.lastUsed = time.Now()
	s.mu.Unlock()
	return client, sessID, nil
}

func (s *pooledSession) closeClient() {
	s.mu.Lock()
	cli := s.client
	s.client = nil
	s.acpSessionID = ""
	s.mu.Unlock()
	if cli != nil {
		_ = cli.Close()
	}
}

func (r *activeRun) abort() {
	r.cancelAllPerms()
	r.mu.Lock()
	cancel := r.cancel
	sess := r.session
	acpSessID := r.acpSessionID
	r.mu.Unlock()
	if sess != nil && acpSessID != "" {
		sess.mu.Lock()
		cli := sess.client
		sess.mu.Unlock()
		if cli != nil && cli.Alive() {
			_ = cli.Cancel(acpSessID)
		}
	}
	if cancel != nil {
		cancel()
	}
}

func (r *activeRun) cancelAllPerms() {
	r.permMu.Lock()
	for k, ch := range r.pendingPerms {
		select {
		case ch <- PermissionOutcome{Cancelled: true}:
		default:
		}
		delete(r.pendingPerms, k)
	}
	r.permMu.Unlock()
}

// shouldAutoApprove evaluates permission_mode (auto_all | auto_workspace | ask_always).
func shouldAutoApprove(mode, workDir string, req PermissionRequest) bool {
	switch mode {
	case "auto_all":
		return true
	case "ask_always":
		return false
	default: // auto_workspace
		kind := strings.ToLower(strings.TrimSpace(req.Kind))
		if kind == "read" || kind == "search" || kind == "think" || kind == "fetch" {
			return true
		}
		// Reject auto-approval if any target file location escapes the workspace.
		cleanRoot := filepath.Clean(workDir)
		for _, loc := range req.Locations {
			if strings.TrimSpace(loc) == "" {
				continue
			}
			target := loc
			if !filepath.IsAbs(target) {
				target = filepath.Join(cleanRoot, target)
			}
			rel, err := filepath.Rel(cleanRoot, filepath.Clean(target))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return false
			}
		}
		// Guard against destructive or elevated shell commands.
		combined := strings.ToLower(req.Title + " " + req.Detail)
		dangerous := []string{
			"rm -rf /", "rm -rf ~", "sudo ", "mkfs", "dd if=", "shutdown", "reboot",
			"git push --force", "git push -f", "chmod -r 777 /", "drop database",
		}
		for _, pat := range dangerous {
			if strings.Contains(combined, pat) {
				return false
			}
		}
		return true
	}
}

func normalizeToolStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "completed", "done", "succeeded":
		return "completed"
	case "failed", "error", "cancelled":
		return "failed"
	case "pending":
		return "pending"
	default:
		return "running"
	}
}
