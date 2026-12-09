package runtime

import (
	"sync"
)

// Event is pushed over SSE to connected web clients.
type Event struct {
	Type           string `json:"type"`
	ConversationID string `json:"conversation_id,omitempty"`
	BotID          string `json:"bot_id,omitempty"`
	Payload        any    `json:"payload,omitempty"`
}

// Bus provides thread-safe per-conversation and global SSE fan-out.
type Bus struct {
	mu     sync.RWMutex
	convs  map[string]map[chan Event]struct{}
	global map[chan Event]struct{}
}

func NewBus() *Bus {
	return &Bus{
		convs:  map[string]map[chan Event]struct{}{},
		global: map[chan Event]struct{}{},
	}
}

func (b *Bus) Subscribe(convID string) (<-chan Event, func()) {
	ch := make(chan Event, 128)
	b.mu.Lock()
	if b.convs[convID] == nil {
		b.convs[convID] = map[chan Event]struct{}{}
	}
	b.convs[convID][ch] = struct{}{}
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		if subs, ok := b.convs[convID]; ok {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(b.convs, convID)
			}
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *Bus) SubscribeGlobal() (<-chan Event, func()) {
	ch := make(chan Event, 128)
	b.mu.Lock()
	b.global[ch] = struct{}{}
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		delete(b.global, ch)
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *Bus) Publish(convID string, evt Event) {
	evt.ConversationID = convID
	b.mu.RLock()
	subs := b.convs[convID]
	for ch := range subs {
		select {
		case ch <- evt:
		default:
		}
	}
	b.mu.RUnlock()
}

func (b *Bus) PublishGlobal(evt Event) {
	b.mu.RLock()
	for ch := range b.global {
		select {
		case ch <- evt:
		default:
		}
	}
	b.mu.RUnlock()
}
