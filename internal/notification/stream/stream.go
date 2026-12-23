package stream

import (
	"errors"
	"sync"

	"github.com/google/uuid"
)

type Config struct {
	MaxPerUser int `mapstructure:"max_per_user"`
	MaxTotal   int `mapstructure:"max_total"`
}

func DefaultConfig() Config {
	return Config{MaxPerUser: 10, MaxTotal: 10000}
}

func (c Config) Validate() error {
	if c.MaxPerUser <= 0 || c.MaxTotal <= 0 {
		return errors.New("notification stream limits must be positive")
	}

	return nil
}

type Hub struct {
	mu          sync.Mutex
	subscribers map[uuid.UUID]map[chan struct{}]struct{}
	count       int
	maxPerUser  int
	maxTotal    int
}

func New(cfg Config) *Hub {
	return &Hub{
		subscribers: make(map[uuid.UUID]map[chan struct{}]struct{}),
		maxPerUser:  cfg.MaxPerUser,
		maxTotal:    cfg.MaxTotal,
	}
}

func (h *Hub) Subscribe(userID uuid.UUID) (<-chan struct{}, func(), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.count >= h.maxTotal || len(h.subscribers[userID]) >= h.maxPerUser {
		return nil, nil, false
	}

	ch := make(chan struct{}, 1)
	if h.subscribers[userID] == nil {
		h.subscribers[userID] = make(map[chan struct{}]struct{})
	}
	h.subscribers[userID][ch] = struct{}{}
	h.count++

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			delete(h.subscribers[userID], ch)
			h.count--
			if len(h.subscribers[userID]) == 0 {
				delete(h.subscribers, userID)
			}
		})
	}, true
}

func (h *Hub) Notify(userID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for ch := range h.subscribers[userID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
