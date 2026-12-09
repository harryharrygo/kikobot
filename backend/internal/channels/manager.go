package channels

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

// DispatchFunc sends an inbound IM message to the bound KikoBot Bot and waits for its final reply.
type DispatchFunc func(ctx context.Context, convID, botID, text string) (reply string, err error)

// TestResult reports credential & transport verification for an IM channel.
type TestResult struct {
	OK          bool   `json:"ok"`
	LatencyMs   int64  `json:"latency_ms"`
	BotIdentity string `json:"bot_identity,omitempty"`
	Message     string `json:"message"`
}

// InboundMessage is the normalized message extracted from any IM platform.
type InboundMessage struct {
	EventID    string
	MessageID  string
	ChatID     string
	ChatType   string // direct | group
	ChatTitle  string
	SenderID   string
	SenderName string
	Text       string
	Mentioned  bool
}

type channelWorker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type dedupeSet struct {
	mu    sync.Mutex
	order []string
	items map[string]struct{}
	cap   int
}

func newDedupeSet(capacity int) *dedupeSet {
	if capacity <= 0 {
		capacity = 512
	}
	return &dedupeSet{items: map[string]struct{}{}, cap: capacity}
}

func (d *dedupeSet) MarkIfNew(key string) bool {
	if key == "" {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.items[key]; exists {
		return false
	}
	if len(d.order) >= d.cap {
		oldest := d.order[0]
		d.order = d.order[1:]
		delete(d.items, oldest)
	}
	d.items[key] = struct{}{}
	d.order = append(d.order, key)
	return true
}

// Manager supervises live outbound IM channel connections (Feishu, DingTalk, WeCom, Telegram)
// and bridges inbound messages to bound KikoBot Bots.
type Manager struct {
	store *store.Store

	hookMu        sync.RWMutex
	dispatchFn    DispatchFunc
	onStatusEvent func(channelID string)

	mu      sync.Mutex
	workers map[string]*channelWorker
	dedupes map[string]*dedupeSet
	stopped bool
}

func NewManager(st *store.Store) *Manager {
	return &Manager{
		store:   st,
		workers: map[string]*channelWorker{},
		dedupes: map[string]*dedupeSet{},
	}
}

func (m *Manager) SetHooks(dispatch DispatchFunc, onStatus func(channelID string)) {
	m.hookMu.Lock()
	m.dispatchFn = dispatch
	m.onStatusEvent = onStatus
	m.hookMu.Unlock()
}

func (m *Manager) notifyChanged(channelID string) {
	m.hookMu.RLock()
	fn := m.onStatusEvent
	m.hookMu.RUnlock()
	if fn != nil {
		fn(channelID)
	}
}

// StartAll launches background runners for every enabled IM channel in SQLite.
func (m *Manager) StartAll() {
	list, err := m.store.ListIMChannels()
	if err != nil {
		log.Printf("[channels] list failed: %v", err)
		return
	}
	for _, ch := range list {
		if ch.Enabled {
			m.SyncChannel(ch.ID)
		} else {
			_ = m.store.RecordIMChannelStatus(ch.ID, "disconnected", "", "")
		}
	}
}

// Shutdown cleanly terminates all running IM channel connections.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.stopped = true
	workers := make([]*channelWorker, 0, len(m.workers))
	for id, w := range m.workers {
		workers = append(workers, w)
		delete(m.workers, id)
	}
	m.mu.Unlock()

	for _, w := range workers {
		w.cancel()
	}
	for _, w := range workers {
		select {
		case <-w.done:
		case <-time.After(3 * time.Second):
		}
	}
}

// StopChannel disconnects a single channel if running.
func (m *Manager) StopChannel(id string) {
	m.mu.Lock()
	w := m.workers[id]
	delete(m.workers, id)
	m.mu.Unlock()
	if w != nil {
		w.cancel()
		select {
		case <-w.done:
		case <-time.After(3 * time.Second):
		}
	}
}

// SyncChannel stops any existing runner for `id` and starts a fresh one if enabled.
func (m *Manager) SyncChannel(id string) {
	m.StopChannel(id)

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	ch, err := m.store.GetIMChannel(id)
	if err != nil {
		return
	}
	if !ch.Enabled {
		_ = m.store.RecordIMChannelStatus(id, "disconnected", "", "")
		m.notifyChanged(id)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	w := &channelWorker{cancel: cancel, done: done}

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		cancel()
		close(done)
		return
	}
	m.workers[id] = w
	if _, ok := m.dedupes[id]; !ok {
		m.dedupes[id] = newDedupeSet(512)
	}
	m.mu.Unlock()

	go m.superviseLoop(ctx, done, ch)
}

func (m *Manager) superviseLoop(ctx context.Context, done chan struct{}, ch store.IMChannel) {
	defer close(done)
	backoff := 2 * time.Second

	for {
		if ctx.Err() != nil {
			_ = m.store.RecordIMChannelStatus(ch.ID, "disconnected", "", "")
			m.notifyChanged(ch.ID)
			return
		}
		// Reload latest config each reconnect attempt.
		fresh, err := m.store.GetIMChannel(ch.ID)
		if err != nil || !fresh.Enabled {
			_ = m.store.RecordIMChannelStatus(ch.ID, "disconnected", "", "")
			m.notifyChanged(ch.ID)
			return
		}
		ch = fresh

		m.setStatus(ch.ID, "connecting", "", "")
		startedAt := time.Now()
		var runErr error
		switch ch.Platform {
		case "feishu":
			runErr = m.runFeishu(ctx, ch)
		case "dingtalk":
			runErr = m.runDingTalk(ctx, ch)
		case "wecom":
			runErr = m.runWeCom(ctx, ch)
		case "telegram":
			runErr = m.runTelegram(ctx, ch)
		default:
			runErr = fmt.Errorf("不支持的平台: %s", ch.Platform)
		}

		if ctx.Err() != nil {
			_ = m.store.RecordIMChannelStatus(ch.ID, "disconnected", "", "")
			m.notifyChanged(ch.ID)
			return
		}
		if time.Since(startedAt) > 30*time.Second {
			backoff = 2 * time.Second
		}
		errMsg := "连接已断开，准备自动重连"
		if runErr != nil {
			errMsg = runErr.Error()
		}
		m.setStatus(ch.ID, "error", "", errMsg)
		log.Printf("[channels] %s (%s) disconnected: %s; retrying in %s", ch.Name, ch.Platform, errMsg, backoff)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = m.store.RecordIMChannelStatus(ch.ID, "disconnected", "", "")
			m.notifyChanged(ch.ID)
			return
		case <-timer.C:
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func (m *Manager) setStatus(channelID, status, botIdentity, lastErr string) {
	_ = m.store.RecordIMChannelStatus(channelID, status, botIdentity, lastErr)
	m.notifyChanged(channelID)
}

// Test verifies real platform credentials without starting a persistent loop.
func (m *Manager) Test(ctx context.Context, ch store.IMChannel) TestResult {
	start := time.Now()
	testCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var (
		identity string
		err      error
	)
	switch ch.Platform {
	case "feishu":
		identity, err = testFeishu(testCtx, ch)
	case "dingtalk":
		identity, err = testDingTalk(testCtx, ch)
	case "wecom":
		identity, err = testWeCom(testCtx, ch)
	case "telegram":
		identity, err = testTelegram(testCtx, ch)
	default:
		err = fmt.Errorf("不支持的 IM 平台: %s", ch.Platform)
	}
	latency := time.Since(start).Milliseconds()
	if err != nil {
		if ch.ID != "" {
			m.setStatus(ch.ID, "error", "", err.Error())
		}
		return TestResult{
			OK:        false,
			LatencyMs: latency,
			Message:   err.Error(),
		}
	}
	if ch.ID != "" && identity != "" {
		_ = m.store.RecordIMChannelStatus(ch.ID, ch.Status, identity, "")
		m.notifyChanged(ch.ID)
	}
	msg := fmt.Sprintf("凭证校验通过（%d ms）", latency)
	if identity != "" {
		msg = fmt.Sprintf("凭证校验通过（%d ms）· %s", latency, identity)
	}
	return TestResult{
		OK:          true,
		LatencyMs:   latency,
		BotIdentity: identity,
		Message:     msg,
	}
}

// shouldRespond enforces channel trigger_mode rules cleanly.
func shouldRespond(triggerMode, chatType string, mentioned bool) bool {
	isGroup := chatType == "group"
	switch triggerMode {
	case "direct_only":
		return !isGroup
	case "all_messages":
		return true
	default: // mention_in_group
		if !isGroup {
			return true
		}
		return mentioned
	}
}

func platformPrefix(platform, chatType string) string {
	base := map[string]string{
		"feishu":   "飞书",
		"dingtalk": "钉钉",
		"wecom":    "企微",
		"telegram": "Telegram",
	}[platform]
	if base == "" {
		base = platform
	}
	if chatType == "group" {
		return "[" + base + "群]"
	}
	return "[" + base + "]"
}

func (m *Manager) handleInbound(ctx context.Context, ch store.IMChannel, msg InboundMessage, replyFn func(context.Context, string) error) {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}
	if !shouldRespond(ch.TriggerMode, msg.ChatType, msg.Mentioned) {
		return
	}

	// Deduplicate redeliveries.
	dedupeKey := msg.EventID
	if dedupeKey == "" {
		dedupeKey = msg.MessageID
	}
	m.mu.Lock()
	ds := m.dedupes[ch.ID]
	if ds == nil {
		ds = newDedupeSet(512)
		m.dedupes[ch.ID] = ds
	}
	m.mu.Unlock()
	if !ds.MarkIfNew(dedupeKey) {
		return
	}

	_ = m.store.RecordIMChannelInbound(ch.ID)
	m.notifyChanged(ch.ID)

	// Reload channel to pick up latest bot_id binding.
	if fresh, err := m.store.GetIMChannel(ch.ID); err == nil {
		ch = fresh
	}

	titleLabel := strings.TrimSpace(msg.ChatTitle)
	if titleLabel == "" {
		titleLabel = strings.TrimSpace(msg.SenderName)
	}
	if titleLabel == "" {
		titleLabel = shortID(msg.ChatID)
	}
	convTitle := fmt.Sprintf("%s %s", platformPrefix(ch.Platform, msg.ChatType), titleLabel)
	conv, err := m.store.GetOrCreateIMChatConversation(ch.ID, ch.BotID, msg.ChatID, msg.ChatType, convTitle)
	if err != nil {
		log.Printf("[channels] map conversation failed for %s: %v", ch.Name, err)
		return
	}

	promptText := text
	if msg.ChatType == "group" && strings.TrimSpace(msg.SenderName) != "" {
		promptText = fmt.Sprintf("[%s]: %s", strings.TrimSpace(msg.SenderName), text)
	}

	m.hookMu.RLock()
	dispatch := m.dispatchFn
	m.hookMu.RUnlock()
	if dispatch == nil {
		log.Printf("[channels] dispatch hook not configured")
		return
	}

	turnCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	reply, dispErr := dispatch(turnCtx, conv.ID, ch.BotID, promptText)
	if dispErr != nil && strings.TrimSpace(reply) == "" {
		reply = "处理消息时出现异常：" + dispErr.Error()
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return
	}
	if replyFn != nil {
		replyCtx, rCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer rCancel()
		if err := replyFn(replyCtx, reply); err != nil {
			log.Printf("[channels] reply delivery failed (%s / %s): %v", ch.Platform, ch.Name, err)
		}
	}
}

func shortID(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 10 {
		return s
	}
	return s[:10]
}

// ValidateChannelInput checks required platform credentials on save.
func ValidateChannelInput(platform string, cfg, sec map[string]string, existingSec map[string]string) error {
	meta, ok := FindPlatform(platform)
	if !ok {
		return fmt.Errorf("%w: 不支持的 IM 平台 %q", store.ErrInvalid, platform)
	}
	for _, f := range meta.Fields {
		if !f.Required {
			continue
		}
		if f.Secret {
			v := strings.TrimSpace(sec[f.Key])
			if v == "" || strings.Contains(v, "••••") {
				v = strings.TrimSpace(existingSec[f.Key])
			}
			if v == "" {
				return fmt.Errorf("%w: 请填写 %s", store.ErrInvalid, f.Label)
			}
		} else if strings.TrimSpace(cfg[f.Key]) == "" {
			return fmt.Errorf("%w: 请填写 %s", store.ErrInvalid, f.Label)
		}
	}
	return nil
}

// Ensure unused errors import isn't triggered.
var _ = errors.New
