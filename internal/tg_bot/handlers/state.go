package handlers

import (
	"sync"
	"time"
)

// Состояния ниже обозначают ожидаемый следующий ввод пользователя.
const (
	// addUserState обозначает ожидание имени добавляемого пользователя.
	addUserState = "add_user"
	// removeUserState обозначает ожидание имени удаляемого пользователя.
	removeUserState = "remove_user"
)

// State хранит промежуточные состояния диалогов по идентификатору чата.
type State struct {
	// s сопоставляет чат с состоянием диалога.
	s map[int64]string
	// msg сохраняет сообщение для продолжения диалога.
	msg map[int64]string
	// timers хранит таймеры очистки состояния для каждого чата.
	timers map[int64]*time.Timer
	// mu защищает состояние диалогов от параллельного доступа.
	mu sync.RWMutex
	// cleanUpTime задаёт время удаления устаревшего состояния.
	cleanUpTime time.Duration
}

// NewState создаёт хранилище состояний диалогов с временем очистки.
func NewState(cleanUpTime time.Duration) *State {
	return &State{
		s:           make(map[int64]string),
		msg:         make(map[int64]string),
		timers:      make(map[int64]*time.Timer),
		mu:          sync.RWMutex{},
		cleanUpTime: cleanUpTime,
	}
}

// set устанавливает состояние диалога для указанного чата.
func (s *State) set(chatID int64, state string) {
	s.mu.Lock()

	s.s[chatID] = state
	s.mu.Unlock()
	s.cleanUpAfter(chatID, s.cleanUpTime)
}

// cleanUpAfter переносит очистку состояния чата, отменяя прежний таймер.
func (s *State) cleanUpAfter(chatID int64, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Один чат должен иметь только один активный таймер очистки.
	if oldTimer, exists := s.timers[chatID]; exists {
		oldTimer.Stop()
	}

	// После истечения срока очищаются и состояние, и сообщение, и сам таймер.
	timer := time.AfterFunc(d, func() {
		s.mu.Lock()
		delete(s.s, chatID)
		delete(s.msg, chatID)
		delete(s.timers, chatID)
		s.mu.Unlock()
	})

	s.timers[chatID] = timer
}
