package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/acp"
	"github.com/unrealm-ai/kikobot/backend/internal/config"
	"github.com/unrealm-ai/kikobot/backend/internal/connectors"
	"github.com/unrealm-ai/kikobot/backend/internal/pi"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type BotRuntimeStatus struct {
	BotID      string `json:"bot_id"`
	Busy       bool   `json:"busy"`
	PiRunning  bool   `json:"pi_running"`
	ActiveTool string `json:"active_tool,omitempty"`
}

type LivePiInfo struct {
	Key            string `json:"key"`
	ConversationID string `json:"conversation_id"`
	BotID          string `json:"bot_id"`
	NativeSession  string `json:"native_session_id"`
	WorkDir        string `json:"work_dir"`
	Busy           bool   `json:"busy"`
	ActiveTool     string `json:"active_tool,omitempty"`
	IdleSeconds    int64  `json:"idle_seconds"`
}

type piWorker struct {
	mu            sync.Mutex
	key           string
	convID        string
	botID         string
	workDir       string
	configVersion int
	client        *pi.Client
	busy          bool
	activeTool    string
	activeMsgID   string
	cancelTurn    context.CancelFunc
	lastUsed      time.Time
}

type groupRunner struct {
	mu     sync.Mutex
	active bool
	cancel context.CancelFunc
}

// Manager owns all live Pi subprocesses (one Pi per Bot conversation),
// idle reclamation, real-time SSE streaming, steering, and group chat orchestration.
type Manager struct {
	cfg        *config.Config
	store      *store.Store
	connectors *connectors.Service
	acpMgr     *acp.Manager
	bus        *Bus
	mu         sync.Mutex
	workers    map[string]*piWorker
	groups     map[string]*groupRunner
	stopCh     chan struct{}
	wg         sync.WaitGroup
}

func NewManager(cfg *config.Config, st *store.Store, connSvc *connectors.Service, acpMgr *acp.Manager) *Manager {
	m := &Manager{
		cfg:        cfg,
		store:      st,
		connectors: connSvc,
		acpMgr:     acpMgr,
		bus:        NewBus(),
		workers:    map[string]*piWorker{},
		groups:     map[string]*groupRunner{},
		stopCh:     make(chan struct{}),
	}
	if acpMgr != nil {
		acpMgr.SetHooks(
			func(convID, botID, eventType string, payload any) {
				if convID == "" {
					m.bus.PublishGlobal(Event{Type: eventType, BotID: botID, Payload: payload})
				} else {
					m.bus.Publish(convID, Event{Type: eventType, BotID: botID, Payload: payload})
				}
			},
			func(convID, botID string) (string, string) {
				key := convID + "__" + botID
				m.mu.Lock()
				w := m.workers[key]
				m.mu.Unlock()
				if w == nil {
					return "", ""
				}
				w.mu.Lock()
				defer w.mu.Unlock()
				return w.activeMsgID, w.workDir
			},
			func(convID, botID, label string) {
				key := convID + "__" + botID
				m.mu.Lock()
				w := m.workers[key]
				m.mu.Unlock()
				if w != nil {
					w.mu.Lock()
					w.activeTool = label
					w.mu.Unlock()
					m.publishBotStatus(botID)
				}
			},
		)
	}
	m.wg.Add(1)
	go m.reapLoop()
	return m
}

func (m *Manager) Bus() *Bus { return m.bus }

func (m *Manager) Shutdown() {
	close(m.stopCh)
	m.wg.Wait()

	m.mu.Lock()
	groups := make([]*groupRunner, 0, len(m.groups))
	for _, g := range m.groups {
		groups = append(groups, g)
	}
	workers := make([]*piWorker, 0, len(m.workers))
	for _, w := range m.workers {
		workers = append(workers, w)
	}
	m.workers = map[string]*piWorker{}
	m.mu.Unlock()

	for _, g := range groups {
		g.mu.Lock()
		if g.cancel != nil {
			g.cancel()
		}
		g.mu.Unlock()
	}
	for _, w := range workers {
		w.mu.Lock()
		if w.cancelTurn != nil {
			w.cancelTurn()
		}
		client := w.client
		w.client = nil
		w.mu.Unlock()
		if client != nil {
			_ = client.Close()
		}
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
	candidates := make([]*piWorker, 0, len(m.workers))
	for _, w := range m.workers {
		candidates = append(candidates, w)
	}
	m.mu.Unlock()

	for _, w := range candidates {
		w.mu.Lock()
		shouldClose := !w.busy && w.client != nil && now.Sub(w.lastUsed) > m.cfg.IdleTimeout
		var client *pi.Client
		botID := w.botID
		if shouldClose {
			client = w.client
			w.client = nil
		}
		w.mu.Unlock()
		if client != nil {
			_ = client.Close()
			m.publishBotStatus(botID)
		}
	}
}

func (m *Manager) getOrCreateWorker(convID, botID string) *piWorker {
	key := convID + "__" + botID
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.workers[key]; ok {
		return w
	}
	w := &piWorker{
		key:      key,
		convID:   convID,
		botID:    botID,
		lastUsed: time.Now(),
	}
	m.workers[key] = w
	return w
}

func (m *Manager) getGroupRunner(convID string) *groupRunner {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g, ok := m.groups[convID]; ok {
		return g
	}
	g := &groupRunner{}
	m.groups[convID] = g
	return g
}

func (m *Manager) BotStatus(botID string) BotRuntimeStatus {
	st := BotRuntimeStatus{BotID: botID}
	m.mu.Lock()
	workers := make([]*piWorker, 0)
	for _, w := range m.workers {
		if w.botID == botID {
			workers = append(workers, w)
		}
	}
	m.mu.Unlock()
	for _, w := range workers {
		w.mu.Lock()
		if w.client != nil && w.client.Alive() {
			st.PiRunning = true
		}
		if w.busy {
			st.Busy = true
			if w.activeTool != "" && st.ActiveTool == "" {
				st.ActiveTool = w.activeTool
			}
		}
		w.mu.Unlock()
	}
	return st
}

func (m *Manager) ConversationBusy(convID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g, ok := m.groups[convID]; ok {
		g.mu.Lock()
		active := g.active
		g.mu.Unlock()
		if active {
			return true
		}
	}
	for _, w := range m.workers {
		if w.convID == convID {
			w.mu.Lock()
			busy := w.busy
			w.mu.Unlock()
			if busy {
				return true
			}
		}
	}
	return false
}

func (m *Manager) LivePiList() []LivePiInfo {
	m.mu.Lock()
	workers := make([]*piWorker, 0, len(m.workers))
	for _, w := range m.workers {
		workers = append(workers, w)
	}
	m.mu.Unlock()

	now := time.Now()
	out := []LivePiInfo{}
	for _, w := range workers {
		w.mu.Lock()
		if w.client != nil && w.client.Alive() {
			idle := int64(0)
			if !w.busy {
				idle = int64(now.Sub(w.lastUsed).Seconds())
			}
			out = append(out, LivePiInfo{
				Key:            w.key,
				ConversationID: w.convID,
				BotID:          w.botID,
				NativeSession:  w.client.SessionID(),
				WorkDir:        w.workDir,
				Busy:           w.busy,
				ActiveTool:     w.activeTool,
				IdleSeconds:    idle,
			})
		}
		w.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func (m *Manager) publishBotStatus(botID string) {
	st := m.BotStatus(botID)
	m.bus.PublishGlobal(Event{
		Type:    "bot.status",
		BotID:   botID,
		Payload: st,
	})
}

type SendResult struct {
	Message store.Message `json:"message"`
	Mode    string        `json:"mode"` // started | steered
}

// SendUserMessage persists a user message and dispatches it to the target Bot Pi(s).
func (m *Manager) SendUserMessage(ctx context.Context, convID, text string, attachments []store.Attachment, explicitMentions []string) (SendResult, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(attachments) == 0 {
		return SendResult{}, fmt.Errorf("%w: 消息内容不能为空", store.ErrInvalid)
	}
	conv, err := m.store.GetConversation(convID)
	if err != nil {
		return SendResult{}, err
	}

	var mentionedIDs []string
	var mentionAll bool
	if conv.Kind == "group" {
		mentionedIDs, mentionAll = resolveMentions(text, explicitMentions, conv.Members)
	}

	userMsg := store.Message{
		ID:             store.NewID("msg"),
		ConversationID: conv.ID,
		Role:           "user",
		SenderName:     "你",
		Content:        text,
		Attachments:    attachments,
		Mentions:       mentionedIDs,
		Status:         "completed",
	}
	if err := m.store.CreateMessage(&userMsg); err != nil {
		return SendResult{}, err
	}
	m.bus.Publish(conv.ID, Event{Type: "message.created", Payload: userMsg})
	m.bus.PublishGlobal(Event{Type: "conversation.updated", ConversationID: conv.ID, BotID: conv.BotID})

	if conv.Kind == "direct" {
		return m.dispatchDirect(ctx, conv, userMsg)
	}
	return m.dispatchGroup(conv, userMsg, mentionedIDs, mentionAll)
}

func (m *Manager) dispatchDirect(ctx context.Context, conv store.Conversation, userMsg store.Message) (SendResult, error) {
	bot, err := m.store.GetBot(conv.BotID)
	if err != nil {
		return SendResult{}, err
	}
	promptText := formatUserPrompt(userMsg.Content, userMsg.Attachments)
	w := m.getOrCreateWorker(conv.ID, bot.ID)

	// If Pi is currently running a turn for this Bot, steer it live!
	w.mu.Lock()
	isBusy := w.busy && w.client != nil && w.client.Alive()
	client := w.client
	w.mu.Unlock()
	if isBusy {
		steerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		disp, steerErr := client.Steer(steerCtx, promptText)
		cancel()
		if steerErr == nil {
			m.bus.Publish(conv.ID, Event{
				Type:  "run.steered",
				BotID: bot.ID,
				Payload: map[string]any{
					"bot_id":      bot.ID,
					"message_id":  userMsg.ID,
					"disposition": disp,
				},
			})
			return SendResult{Message: userMsg, Mode: "steered"}, nil
		}
	}

	go func() {
		_, _ = m.runBotTurn(context.Background(), conv, bot, promptText, conv.EffectiveWorkDir)
	}()
	return SendResult{Message: userMsg, Mode: "started"}, nil
}

// ExecuteChannelTurn persists an inbound IM message into the bound conversation,
// executes the target Bot's Pi turn synchronously (streaming live to any open Web UI),
// and returns the final assistant reply text for delivery back to the IM platform.
func (m *Manager) ExecuteChannelTurn(ctx context.Context, convID, botID, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	conv, err := m.store.GetConversation(convID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(botID) == "" {
		botID = conv.BotID
	}
	bot, err := m.store.GetBot(botID)
	if err != nil {
		return "", err
	}

	userMsg := store.Message{
		ID:             store.NewID("msg"),
		ConversationID: conv.ID,
		Role:           "user",
		SenderName:     "IM 消息",
		Content:        text,
		Status:         "completed",
	}
	if err := m.store.CreateMessage(&userMsg); err != nil {
		return "", err
	}
	m.bus.Publish(conv.ID, Event{Type: "message.created", Payload: userMsg})
	m.bus.PublishGlobal(Event{Type: "conversation.updated", ConversationID: conv.ID, BotID: conv.BotID})

	// Serialize back-to-back IM messages on the same (conv, bot) worker up to 90s.
	w := m.getOrCreateWorker(conv.ID, bot.ID)
	deadline := time.Now().Add(90 * time.Second)
	for {
		w.mu.Lock()
		busy := w.busy
		w.mu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			return "", errors.New("机器人仍在处理上一条消息，请稍后再试")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}

	replyMsg, runErr := m.runBotTurn(ctx, conv, bot, text, conv.EffectiveWorkDir)
	return strings.TrimSpace(replyMsg.Content), runErr
}

func (m *Manager) dispatchGroup(conv store.Conversation, userMsg store.Message, mentionedIDs []string, mentionAll bool) (SendResult, error) {
	if len(conv.Members) == 0 {
		return SendResult{Message: userMsg, Mode: "started"}, nil
	}

	var targets []store.Bot
	byID := map[string]store.Bot{}
	for _, b := range conv.Members {
		byID[b.ID] = b
	}
	if mentionAll {
		targets = append(targets, conv.Members...)
	} else if len(mentionedIDs) > 0 {
		for _, id := range mentionedIDs {
			if b, ok := byID[id]; ok {
				targets = append(targets, b)
			}
		}
	} else {
		// Default to the first member (e.g., Kiko if present).
		targets = append(targets, conv.Members[0])
	}

	// If only a single target is already busy in this group, steer it directly.
	if len(targets) == 1 {
		w := m.getOrCreateWorker(conv.ID, targets[0].ID)
		w.mu.Lock()
		isBusy := w.busy && w.client != nil && w.client.Alive()
		client := w.client
		w.mu.Unlock()
		if isBusy {
			steerText := fmt.Sprintf("[群聊插话 · 发言人: 你] %s", formatUserPrompt(userMsg.Content, userMsg.Attachments))
			steerCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			disp, steerErr := client.Steer(steerCtx, steerText)
			cancel()
			if steerErr == nil {
				_ = m.store.UpdatePiSessionLastSeenSeq(conv.ID, targets[0].ID, userMsg.Seq)
				m.bus.Publish(conv.ID, Event{
					Type:  "run.steered",
					BotID: targets[0].ID,
					Payload: map[string]any{
						"bot_id":      targets[0].ID,
						"message_id":  userMsg.ID,
						"disposition": disp,
					},
				})
				return SendResult{Message: userMsg, Mode: "steered"}, nil
			}
		}
	}

	go m.runGroupSequence(conv.ID, targets)
	return SendResult{Message: userMsg, Mode: "started"}, nil
}

func (m *Manager) runGroupSequence(convID string, initialTargets []store.Bot) {
	gr := m.getGroupRunner(convID)
	gr.mu.Lock()
	if gr.active && gr.cancel != nil {
		// Cancel previous orchestrator queue cleanly only if user explicitly stops;
		// here wait briefly isn't ideal, so cancel? Better: serialize via channel or wait.
		// Wait: release lock and wait until previous turn settles or stops.
		gr.mu.Unlock()
		for i := 0; i < 60; i++ {
			time.Sleep(250 * time.Millisecond)
			gr.mu.Lock()
			if !gr.active {
				break
			}
			gr.mu.Unlock()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	gr.active = true
	gr.cancel = cancel
	gr.mu.Unlock()

	defer func() {
		cancel()
		gr.mu.Lock()
		gr.active = false
		gr.cancel = nil
		gr.mu.Unlock()
		m.bus.Publish(convID, Event{Type: "run.status", Payload: map[string]any{"busy": false}})
	}()

	conv, err := m.store.GetConversation(convID)
	if err != nil {
		return
	}
	byID := map[string]store.Bot{}
	memberNames := make([]string, 0, len(conv.Members))
	for _, b := range conv.Members {
		byID[b.ID] = b
		memberNames = append(memberNames, b.Name)
	}

	type queueItem struct {
		bot store.Bot
		hop int
	}
	queue := make([]queueItem, 0, len(initialTargets))
	for _, b := range initialTargets {
		queue = append(queue, queueItem{bot: b, hop: 0})
	}
	maxHops := conv.MaxRelayHops
	if maxHops <= 0 {
		maxHops = 3
	}

	for len(queue) > 0 {
		if ctx.Err() != nil {
			return
		}
		item := queue[0]
		queue = queue[1:]

		// Refresh bot config before running.
		freshBot, botErr := m.store.GetBot(item.bot.ID)
		if botErr != nil {
			continue
		}
		ps, psErr := m.store.GetOrCreatePiSession(conv.ID, freshBot.ID)
		if psErr != nil {
			continue
		}
		deltaMsgs, _ := m.store.ListMessagesSince(conv.ID, ps.LastSeenSeq, 30)
		prompt := buildGroupPrompt(conv, freshBot, memberNames, deltaMsgs)

		replyMsg, runErr := m.runBotTurn(ctx, conv, freshBot, prompt, conv.EffectiveWorkDir)
		latestSeq := replyMsg.Seq
		if len(deltaMsgs) > 0 && deltaMsgs[len(deltaMsgs)-1].Seq > latestSeq {
			latestSeq = deltaMsgs[len(deltaMsgs)-1].Seq
		}
		if latestSeq > 0 {
			_ = m.store.UpdatePiSessionLastSeenSeq(conv.ID, freshBot.ID, latestSeq)
		}
		if runErr != nil || ctx.Err() != nil {
			continue
		}

		// Optional bot-to-bot @ handoff if this bot explicitly mentioned another group member.
		if item.hop < maxHops && strings.TrimSpace(replyMsg.Content) != "" {
			nextIDs, _ := resolveMentions(replyMsg.Content, nil, conv.Members)
			for _, nid := range nextIDs {
				if nid == freshBot.ID {
					continue
				}
				if nb, ok := byID[nid]; ok {
					queue = append(queue, queueItem{bot: nb, hop: item.hop + 1})
				}
			}
		}
	}
}

func (m *Manager) runBotTurn(parentCtx context.Context, conv store.Conversation, bot store.Bot, promptText, workDir string) (store.Message, error) {
	if strings.TrimSpace(workDir) == "" {
		workDir = bot.WorkDir
	}

	// Create placeholder streaming assistant message first so the user immediately sees the bot responding.
	assistantMsg := store.Message{
		ID:             store.NewID("msg"),
		ConversationID: conv.ID,
		Role:           "assistant",
		SenderBotID:    bot.ID,
		SenderName:     bot.Name,
		SenderAvatar:   bot.Avatar,
		Status:         "streaming",
	}
	if err := m.store.CreateMessage(&assistantMsg); err != nil {
		return store.Message{}, err
	}
	m.bus.Publish(conv.ID, Event{Type: "message.created", BotID: bot.ID, Payload: assistantMsg})

	failMsg := func(reason string) (store.Message, error) {
		assistantMsg.Status = "failed"
		assistantMsg.ErrorText = reason
		_ = m.store.UpdateMessage(assistantMsg.ID, assistantMsg.Content, assistantMsg.Thinking, "failed", reason, assistantMsg.Usage)
		m.bus.Publish(conv.ID, Event{Type: "message.updated", BotID: bot.ID, Payload: assistantMsg})
		m.bus.Publish(conv.ID, Event{Type: "run.status", BotID: bot.ID, Payload: map[string]any{"busy": false, "bot_id": bot.ID}})
		m.publishBotStatus(bot.ID)
		return assistantMsg, errors.New(reason)
	}

	// 1. Check Pi & Node runtime readiness.
	m.cfg.RefreshRuntime()
	if !m.cfg.NodeOK {
		return failMsg(m.cfg.NodeNote)
	}
	if !m.cfg.PiOK {
		return failMsg(m.cfg.PiNote)
	}

	// 2. Resolve model configuration.
	model, err := m.store.ResolveModelForBot(bot)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return failMsg("尚未配置可用模型：请先点击左下角「配置」→「模型配置」添加一个模型（如 DeepSeek / OpenAI / Claude / Ollama），再继续对话。")
		}
		return failMsg("读取模型配置失败: " + err.Error())
	}

	// 3. Ensure Pi worker & process.
	w := m.getOrCreateWorker(conv.ID, bot.ID)
	turnCtx, cancelTurn := context.WithCancel(parentCtx)

	w.mu.Lock()
	if w.busy {
		w.mu.Unlock()
		cancelTurn()
		return failMsg("该机器人正在处理上一条任务，请稍候或先停止当前任务。")
	}
	w.busy = true
	w.activeTool = ""
	w.activeMsgID = assistantMsg.ID
	w.workDir = workDir
	w.cancelTurn = cancelTurn
	w.lastUsed = time.Now()
	w.mu.Unlock()

	m.bus.Publish(conv.ID, Event{Type: "run.status", BotID: bot.ID, Payload: map[string]any{"busy": true, "bot_id": bot.ID, "message_id": assistantMsg.ID}})
	m.publishBotStatus(bot.ID)

	defer func() {
		cancelTurn()
		w.mu.Lock()
		w.busy = false
		w.activeTool = ""
		w.activeMsgID = ""
		w.cancelTurn = nil
		w.lastUsed = time.Now()
		w.mu.Unlock()
		m.bus.Publish(conv.ID, Event{Type: "run.status", BotID: bot.ID, Payload: map[string]any{"busy": false, "bot_id": bot.ID}})
		m.publishBotStatus(bot.ID)
		m.bus.PublishGlobal(Event{Type: "conversation.updated", ConversationID: conv.ID, BotID: conv.BotID})
	}()

	client, err := m.ensurePiClient(turnCtx, w, conv, bot, model, workDir)
	if err != nil {
		return failMsg("启动 Pi 进程失败: " + err.Error())
	}

	// 4. Stream Pi events into SQLite & SSE!
	var (
		accText      strings.Builder
		turnText     strings.Builder
		accThink     strings.Builder
		turnThink    strings.Builder
		latestUsage  *store.Usage
		lastPersist  = time.Now()
		toolStates   = map[string]*store.ToolCall{}
		toolStarts   = map[string]time.Time{}
		hadToolCalls = false
	)

	currentFullText := func() string {
		a, t := accText.String(), turnText.String()
		if a == "" {
			return t
		}
		if t == "" {
			return a
		}
		return a + "\n\n" + t
	}
	currentFullThink := func() string {
		a, t := accThink.String(), turnThink.String()
		if a == "" {
			return t
		}
		if t == "" {
			return a
		}
		return a + "\n\n" + t
	}
	flushToDB := func(force bool) {
		if !force && time.Since(lastPersist) < 400*time.Millisecond {
			return
		}
		lastPersist = time.Now()
		assistantMsg.Content = currentFullText()
		assistantMsg.Thinking = currentFullThink()
		assistantMsg.Usage = latestUsage
		_ = m.store.UpdateMessage(assistantMsg.ID, assistantMsg.Content, assistantMsg.Thinking, "streaming", "", latestUsage)
	}

	onUpdate := func(u pi.Update) {
		kind, _ := u["type"].(string)
		switch kind {
		case "message_update":
			if usageMap, ok := u["usage"].(map[string]any); ok {
				if parsed := parseUsage(usageMap); parsed != nil {
					latestUsage = parsed
				}
			}
			ame, ok := u["assistantMessageEvent"].(map[string]any)
			if !ok {
				return
			}
			subType, _ := ame["type"].(string)
			switch subType {
			case "text_delta":
				if delta, ok := ame["delta"].(string); ok && delta != "" {
					turnText.WriteString(delta)
					full := currentFullText()
					m.bus.Publish(conv.ID, Event{
						Type:  "message.delta",
						BotID: bot.ID,
						Payload: map[string]any{
							"message_id": assistantMsg.ID,
							"delta":      delta,
							"content":    full,
						},
					})
					flushToDB(false)
				}
			case "thinking_delta":
				if delta, ok := ame["delta"].(string); ok && delta != "" {
					turnThink.WriteString(delta)
					fullThink := currentFullThink()
					m.bus.Publish(conv.ID, Event{
						Type:  "thinking.delta",
						BotID: bot.ID,
						Payload: map[string]any{
							"message_id": assistantMsg.ID,
							"delta":      delta,
							"thinking":   fullThink,
						},
					})
					flushToDB(false)
				}
			}

		case "message_end":
			msgObj, ok := u["message"].(map[string]any)
			if !ok || msgObj["role"] != "assistant" {
				return
			}
			if usageMap, ok := msgObj["usage"].(map[string]any); ok {
				if parsed := parseUsage(usageMap); parsed != nil {
					latestUsage = parsed
				}
			}
			finalTurnText, finalTurnThink := extractBlocks(msgObj["content"])
			if finalTurnText != "" {
				if accText.Len() > 0 {
					accText.WriteString("\n\n")
				}
				accText.WriteString(finalTurnText)
			} else if turnText.Len() > 0 {
				if accText.Len() > 0 {
					accText.WriteString("\n\n")
				}
				accText.WriteString(turnText.String())
			}
			turnText.Reset()

			if finalTurnThink != "" {
				if accThink.Len() > 0 {
					accThink.WriteString("\n\n")
				}
				accThink.WriteString(finalTurnThink)
			} else if turnThink.Len() > 0 {
				if accThink.Len() > 0 {
					accThink.WriteString("\n\n")
				}
				accThink.WriteString(turnThink.String())
			}
			turnThink.Reset()

			flushToDB(true)
			m.bus.Publish(conv.ID, Event{
				Type:  "message.delta",
				BotID: bot.ID,
				Payload: map[string]any{
					"message_id": assistantMsg.ID,
					"content":    currentFullText(),
					"thinking":   currentFullThink(),
				},
			})

		case "tool_execution_start", "tool_execution_update", "tool_execution_end":
			hadToolCalls = true
			tcID, _ := u["toolCallId"].(string)
			if tcID == "" {
				return
			}
			tc := toolStates[tcID]
			if tc == nil {
				now := time.Now()
				toolStarts[tcID] = now
				rawName, _ := u["toolName"].(string)
				srcKind, srcName, displayName := parseToolOrigin(rawName)
				tc = &store.ToolCall{
					ID:             store.NewID("tc"),
					MessageID:      assistantMsg.ID,
					ConversationID: conv.ID,
					BotID:          bot.ID,
					ToolCallID:     tcID,
					ToolName:       displayName,
					SourceKind:     srcKind,
					SourceName:     srcName,
					Status:         "running",
					StartedAt:      now.UTC().Format(time.RFC3339Nano),
				}
				toolStates[tcID] = tc
			}
			if args, ok := u["args"]; ok {
				tc.Args = args
			}
			if kind == "tool_execution_update" {
				if partial, ok := u["partialResult"]; ok {
					tc.ResultText = formatToolResult(partial)
				}
			}
			if kind == "tool_execution_end" {
				isErr, _ := u["isError"].(bool)
				tc.IsError = isErr
				if isErr {
					tc.Status = "failed"
				} else {
					tc.Status = "completed"
				}
				if res, ok := u["result"]; ok {
					tc.ResultText = formatToolResult(res)
					if srv, tool := extractMCPDetails(res); srv != "" {
						tc.SourceKind = "mcp"
						tc.SourceName = srv
						if tool != "" {
							tc.ToolName = tool
						}
					}
				}
				if d, ok := u["durationMs"].(float64); ok && d > 0 {
					tc.DurationMs = int64(d)
				} else if st, ok := toolStarts[tcID]; ok {
					tc.DurationMs = time.Since(st).Milliseconds()
				}
				tc.FinishedAt = store.NowRFC3339()
			}

			// Update active tool indicator for IM sidebar.
			w.mu.Lock()
			if tc.Status == "running" {
				w.activeTool = tc.ToolName
			} else if w.activeTool == tc.ToolName {
				w.activeTool = ""
			}
			w.mu.Unlock()
			m.publishBotStatus(bot.ID)

			_ = m.store.UpsertToolCall(*tc)
			m.bus.Publish(conv.ID, Event{
				Type:    "tool.upsert",
				BotID:   bot.ID,
				Payload: *tc,
			})
		}
	}

	_, promptErr := client.Prompt(turnCtx, promptText, nil, onUpdate)

	assistantMsg.Content = currentFullText()
	assistantMsg.Thinking = currentFullThink()
	assistantMsg.Usage = latestUsage

	switch {
	case promptErr == nil:
		assistantMsg.Status = "completed"
		if strings.TrimSpace(assistantMsg.Content) == "" && hadToolCalls {
			assistantMsg.Content = "（已完成工具调用）"
		}
	case errors.Is(promptErr, pi.ErrPromptAborted) || errors.Is(promptErr, context.Canceled):
		assistantMsg.Status = "interrupted"
		assistantMsg.ErrorText = "已停止执行"
	default:
		assistantMsg.Status = "failed"
		assistantMsg.ErrorText = promptErr.Error()
		// If Pi process died, drop cached client so next turn restarts cleanly from JSONL.
		if !client.Alive() {
			w.mu.Lock()
			if w.client == client {
				w.client = nil
			}
			w.mu.Unlock()
		}
	}

	// Collect finalized tool calls for the SSE update payload.
	if len(toolStates) > 0 {
		tcs := make([]store.ToolCall, 0, len(toolStates))
		for _, tc := range toolStates {
			if tc.Status == "running" {
				tc.Status = "failed"
				tc.IsError = true
				tc.FinishedAt = store.NowRFC3339()
				_ = m.store.UpsertToolCall(*tc)
			}
			tcs = append(tcs, *tc)
		}
		sort.Slice(tcs, func(i, j int) bool { return tcs[i].StartedAt < tcs[j].StartedAt })
		assistantMsg.ToolCalls = tcs
	}

	_ = m.store.UpdateMessage(assistantMsg.ID, assistantMsg.Content, assistantMsg.Thinking, assistantMsg.Status, assistantMsg.ErrorText, assistantMsg.Usage)
	m.bus.Publish(conv.ID, Event{Type: "message.updated", BotID: bot.ID, Payload: assistantMsg})
	return assistantMsg, promptErr
}

func (m *Manager) ensurePiClient(ctx context.Context, w *piWorker, conv store.Conversation, bot store.Bot, model store.ModelProfile, workDir string) (*pi.Client, error) {
	w.mu.Lock()
	existing := w.client
	needRestart := existing == nil || !existing.Alive() || w.configVersion != bot.ConfigVersion || w.workDir != workDir
	if needRestart {
		w.client = nil
	}
	w.mu.Unlock()

	if !needRestart {
		return existing, nil
	}
	if existing != nil {
		_ = existing.Close()
	}

	ps, err := m.store.GetOrCreatePiSession(conv.ID, bot.ID)
	if err != nil {
		return nil, err
	}
	skills, err := m.store.GetSkillsByIDs(bot.SkillIDs)
	if err != nil {
		return nil, err
	}
	skillPaths := make([]string, 0, len(skills))
	for _, sk := range skills {
		skillPaths = append(skillPaths, sk.Path)
	}
	mcps, err := m.store.GetMCPServersByIDs(bot.MCPIDs)
	if err != nil {
		return nil, err
	}
	mcpConfigs := make([]pi.MCPServerConfig, 0, len(mcps))
	for _, srv := range mcps {
		mcpConfigs = append(mcpConfigs, pi.MCPServerConfig{
			Name:        srv.Name,
			Description: srv.Description,
			Transport:   srv.Transport,
			Command:     srv.Command,
			Args:        srv.Args,
			Env:         srv.Env,
			URL:         srv.URL,
			Headers:     srv.Headers,
			Exposure:    srv.Exposure,
			TimeoutSec:  srv.TimeoutSec,
		})
	}
	boundConns, err := m.store.GetConnectorsByIDs(bot.ConnectorIDs)
	if err != nil {
		return nil, err
	}
	if m.connectors != nil && len(boundConns) > 0 {
		mcpConfigs = append(mcpConfigs, m.connectors.ToPiMCPConfigs(boundConns)...)
	}
	workerAgents, err := m.store.GetWorkerAgentsForBot(bot)
	if err != nil {
		return nil, err
	}
	if m.acpMgr != nil && len(workerAgents) > 0 {
		mcpConfigs = append(mcpConfigs, m.acpMgr.ToPiMCPConfig(bot, conv.ID))
	}

	sysPrompt := buildSystemPrompt(bot, conv, workDir, boundConns, workerAgents)
	piCfg := pi.Config{
		NodeBin:      m.cfg.NodeBin,
		PiEntry:      m.cfg.PiEntry,
		SessionDir:   ps.SessionDir,
		RuntimeDir:   filepath.Join(ps.SessionDir, "runtime"),
		WorkDir:      workDir,
		SystemPrompt: sysPrompt,
		Model: pi.Model{
			Protocol:       model.Protocol,
			BaseURL:        model.BaseURL,
			ModelID:        model.ModelID,
			APIKey:         model.APIKey,
			SupportsImages: model.SupportsImages,
			ContextWindow:  model.ContextWindow,
			MaxTokens:      model.MaxTokens,
		},
		ThinkingLevel: bot.ThinkingLevel,
		Tools:         bot.Tools,
		SkillPaths:    skillPaths,
		MCPServers:    mcpConfigs,
	}

	client, err := pi.Start(ctx, piCfg, ps.NativeSessionID)
	if err != nil {
		return nil, err
	}
	_ = m.store.SavePiSessionState(ps.ID, client.SessionID(), bot.ConfigVersion)

	w.mu.Lock()
	w.client = client
	w.configVersion = bot.ConfigVersion
	w.workDir = workDir
	w.lastUsed = time.Now()
	w.mu.Unlock()
	m.publishBotStatus(bot.ID)
	return client, nil
}

// StopConversation aborts all active turns, group relays, and delegated ACP runs in a conversation.
func (m *Manager) StopConversation(convID string) {
	if m.acpMgr != nil {
		m.acpMgr.CancelConversationRuns(convID)
	}
	m.mu.Lock()
	gr := m.groups[convID]
	var workers []*piWorker
	for _, w := range m.workers {
		if w.convID == convID {
			workers = append(workers, w)
		}
	}
	m.mu.Unlock()

	if gr != nil {
		gr.mu.Lock()
		if gr.cancel != nil {
			gr.cancel()
		}
		gr.mu.Unlock()
	}
	for _, w := range workers {
		w.mu.Lock()
		if w.cancelTurn != nil {
			w.cancelTurn()
		}
		client := w.client
		w.mu.Unlock()
		if client != nil {
			go func(c *pi.Client) {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = c.Abort(ctx)
			}(client)
		}
	}
}

// CloseConversationWorkers stops and closes every Pi process bound to a conversation.
func (m *Manager) CloseConversationWorkers(convID string) {
	m.StopConversation(convID)
	m.mu.Lock()
	var workers []*piWorker
	for k, w := range m.workers {
		if w.convID == convID {
			workers = append(workers, w)
			delete(m.workers, k)
		}
	}
	m.mu.Unlock()
	for _, w := range workers {
		w.mu.Lock()
		client := w.client
		w.client = nil
		botID := w.botID
		w.mu.Unlock()
		if client != nil {
			_ = client.Close()
		}
		m.publishBotStatus(botID)
	}
}

// CloseBotWorkers closes every Pi process belonging to a Bot (e.g., on deletion).
func (m *Manager) CloseBotWorkers(botID string) {
	m.mu.Lock()
	var workers []*piWorker
	for k, w := range m.workers {
		if w.botID == botID {
			workers = append(workers, w)
			delete(m.workers, k)
		}
	}
	m.mu.Unlock()
	for _, w := range workers {
		w.mu.Lock()
		if w.cancelTurn != nil {
			w.cancelTurn()
		}
		client := w.client
		w.client = nil
		w.mu.Unlock()
		if client != nil {
			_ = client.Close()
		}
	}
	m.publishBotStatus(botID)
}

// ---------- Prompt & Event Helpers ----------

func buildSystemPrompt(bot store.Bot, conv store.Conversation, workDir string, conns []store.Connector, workerAgents []store.WorkerAgent) string {
	var b strings.Builder
	if strings.TrimSpace(bot.SystemPrompt) != "" {
		b.WriteString(strings.TrimSpace(bot.SystemPrompt))
	} else {
		fmt.Fprintf(&b, "你是 %s", bot.Name)
		if bot.Role != "" {
			fmt.Fprintf(&b, "（%s）", bot.Role)
		}
		b.WriteString("，是运行在 KikoBot 本地客户端中的专属 AI 机器人。")
	}
	fmt.Fprintf(&b, "\n\n当前本地工作目录：%s", workDir)
	if len(conns) > 0 {
		labels := make([]string, 0, len(conns))
		for _, c := range conns {
			item := c.Name
			if c.AccountLabel != "" {
				item += " (" + c.AccountLabel + ")"
			}
			labels = append(labels, item)
		}
		fmt.Fprintf(&b, "\n已授权的外部服务连接器：%s。当用户询问邮件、代码仓库、文档、消息或联网资料时，优先直接调用已挂载的对应 MCP 工具。", strings.Join(labels, "、"))
	}
	if len(workerAgents) > 0 {
		b.WriteString("\n\n【可调度的「干活的 Agent」（通过 ACP 接入）】")
		b.WriteString("\n你是面向用户的总控 Bot，可以自己直接完成轻量任务，也可以把专业执行工作通过 MCP 工具 `dispatch_to_agent` / `dispatch_parallel_agents` 分配给以下本地干活的 Agent，待其完成后验收并汇总回复用户：")
		for _, a := range workerAgents {
			prefMark := ""
			if a.ID == bot.PreferredAgentID {
				prefMark = " [主力首选]"
			}
			caps := strings.Join(a.Capabilities, "、")
			if caps == "" {
				caps = "通用执行"
			}
			fmt.Fprintf(&b, "\n- %s（agent_id: `%s`，类型: `%s`%s）：擅长 %s", a.Name, a.ID, a.Preset, prefMark, caps)
			if strings.TrimSpace(a.Description) != "" {
				fmt.Fprintf(&b, "；%s", strings.TrimSpace(a.Description))
			}
		}
		switch bot.DispatchMode {
		case "prefer_agent":
			b.WriteString("\n分配策略：主力优先。除简单对话与连接器查询外，执行类任务优先委派给上述 [主力首选] Agent 完成，由你负责拆解需求与把关交付。")
		default:
			b.WriteString("\n分配策略：智能自主分配。简单问答、小文件查看或外部连接器（邮件/GitHub/Notion等）操作请直接自己完成；涉及复杂编码、多文件重构、深度代码库分析、脚本测试或专项办公工作时，按各 Agent 擅长领域主动派活（互不冲突的子任务可用 `dispatch_parallel_agents` 并行派发）。")
		}
		if strings.TrimSpace(bot.RoutingHints) != "" {
			fmt.Fprintf(&b, "\n本 Bot 专属分配偏好：%s", strings.TrimSpace(bot.RoutingHints))
		}
		b.WriteString("\n若用户在对话中明确点名某位 Agent（如「让 Codex / Claude Code / AGY / WorkBuddy 来做」），优先遵从用户指定。")
	}
	if conv.Kind == "group" {
		names := make([]string, 0, len(conv.Members))
		for _, mem := range conv.Members {
			names = append(names, mem.Name)
		}
		fmt.Fprintf(&b, "\n你当前位于多机器人协作群聊「%s」中。群成员：%s。", conv.Title, strings.Join(names, "、"))
		b.WriteString("\n请基于群聊上下文专注完成交给你的部分；仅在确实需要某位群成员接力处理时，才在回复中写 `@成员名称`，不要无意义地反复 @ 其他机器人。")
	}
	return b.String()
}

func formatUserPrompt(text string, atts []store.Attachment) string {
	if len(atts) == 0 {
		return text
	}
	var b strings.Builder
	if text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	b.WriteString("附加工作区文件：\n")
	for _, a := range atts {
		fmt.Fprintf(&b, "- %s（路径: `%s`，大小: %d 字节）\n", a.Name, a.Path, a.Size)
	}
	b.WriteString("你可以直接使用 read 等工具读取上述工作区文件。")
	return b.String()
}

func buildGroupPrompt(conv store.Conversation, self store.Bot, memberNames []string, msgs []store.Message) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[群聊「%s」最新动态 · 群成员: %s · 你的身份: %s]\n", conv.Title, strings.Join(memberNames, "、"), self.Name)
	for _, msg := range msgs {
		who := msg.SenderName
		if who == "" {
			who = msg.Role
		}
		fmt.Fprintf(&b, "\n[%s]: %s", who, strings.TrimSpace(msg.Content))
		if len(msg.Attachments) > 0 {
			paths := make([]string, 0, len(msg.Attachments))
			for _, a := range msg.Attachments {
				paths = append(paths, a.Path)
			}
			fmt.Fprintf(&b, " (附件: %s)", strings.Join(paths, ", "))
		}
	}
	fmt.Fprintf(&b, "\n\n请以「%s」的身份直接回应上面的最新需求或问题。", self.Name)
	return b.String()
}

func resolveMentions(text string, explicit []string, members []store.Bot) (ids []string, all bool) {
	lower := strings.ToLower(text)
	if strings.Contains(text, "@所有人") || strings.Contains(lower, "@all") {
		return nil, true
	}
	seen := map[string]bool{}
	valid := map[string]bool{}
	for _, mem := range members {
		valid[mem.ID] = true
	}
	for _, id := range explicit {
		if valid[id] && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	// Match @BotName longest-first to avoid prefix shadowing.
	sorted := append([]store.Bot(nil), members...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i].Name) > len(sorted[j].Name) })
	for _, mem := range sorted {
		token := "@" + strings.ToLower(mem.Name)
		if strings.Contains(lower, token) && !seen[mem.ID] {
			seen[mem.ID] = true
			ids = append(ids, mem.ID)
		}
	}
	return ids, false
}

func parseUsage(m map[string]any) *store.Usage {
	u := &store.Usage{
		Input:       intFromAny(m["input"]),
		Output:      intFromAny(m["output"]),
		CacheRead:   intFromAny(m["cacheRead"]),
		CacheWrite:  intFromAny(m["cacheWrite"]),
		TotalTokens: intFromAny(m["totalTokens"]),
	}
	if u.Input == 0 && u.Output == 0 && u.TotalTokens == 0 {
		return nil
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.Input + u.Output
	}
	return u
}

func intFromAny(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func extractBlocks(raw any) (text string, thinking string) {
	switch v := raw.(type) {
	case string:
		return v, ""
	case []any:
		var tb, thb strings.Builder
		for _, item := range v {
			blk, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch blk["type"] {
			case "text":
				if s, ok := blk["text"].(string); ok {
					tb.WriteString(s)
				}
			case "thinking":
				if s, ok := blk["thinking"].(string); ok {
					thb.WriteString(s)
				}
			}
		}
		return tb.String(), thb.String()
	}
	return "", ""
}

func parseToolOrigin(rawName string) (sourceKind, sourceName, displayName string) {
	if strings.HasPrefix(rawName, "mcp__") {
		rest := strings.TrimPrefix(rawName, "mcp__")
		if idx := strings.Index(rest, "__"); idx > 0 {
			return "mcp", rest[:idx], rest[idx+2:]
		}
		return "mcp", "", rawName
	}
	return "builtin", "pi", rawName
}

func extractMCPDetails(result any) (server, tool string) {
	m, ok := result.(map[string]any)
	if !ok {
		return "", ""
	}
	details, ok := m["details"].(map[string]any)
	if !ok {
		return "", ""
	}
	srv, _ := details["server"].(string)
	tl, _ := details["tool"].(string)
	return srv, tl
}

func formatToolResult(result any) string {
	if result == nil {
		return ""
	}
	if s, ok := result.(string); ok {
		return truncateResult(s)
	}
	if m, ok := result.(map[string]any); ok {
		if content, ok := m["content"].([]any); ok {
			var parts []string
			for _, item := range content {
				if blk, ok := item.(map[string]any); ok {
					if blk["type"] == "text" {
						if txt, ok := blk["text"].(string); ok && txt != "" {
							parts = append(parts, txt)
						}
					} else if blk["type"] == "image" {
						parts = append(parts, "[图片内容]")
					}
				}
			}
			if len(parts) > 0 {
				return truncateResult(strings.Join(parts, "\n"))
			}
		}
	}
	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return ""
	}
	return truncateResult(string(raw))
}

func truncateResult(s string) string {
	const maxBytes = 64 * 1024
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "\n... [输出已截断]"
}
