package handlers

import (
	"sync"
	"time"
)

const (
	addUserState    = "add_user"
	removeUserState = "remove_user"
)

type State struct {
	s           map[int64]string
	msg         map[int64]string
	timers      map[int64]*time.Timer // Храним таймеры для каждого чата
	mu          sync.RWMutex
	cleanUpTime time.Duration
}

func NewState(cleanUpTime time.Duration) *State {
	return &State{
		s:           make(map[int64]string),
		msg:         make(map[int64]string),
		timers:      make(map[int64]*time.Timer),
		mu:          sync.RWMutex{},
		cleanUpTime: cleanUpTime,
	}
}

func (s *State) set(chatID int64, state string) {
	s.mu.Lock()

	s.s[chatID] = state
	s.mu.Unlock()
	s.cleanUpAfter(chatID, s.cleanUpTime)
}

// Очистка с отменой старого таймера.
func (s *State) cleanUpAfter(chatID int64, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Отменяем старый таймер, если он существует
	if oldTimer, exists := s.timers[chatID]; exists {
		oldTimer.Stop()
	}

	// Создаем новый таймер
	timer := time.AfterFunc(d, func() {
		s.mu.Lock()
		delete(s.s, chatID)
		delete(s.msg, chatID)
		delete(s.timers, chatID)
		s.mu.Unlock()
	})

	// Сохраняем таймер в map
	s.timers[chatID] = timer
}
