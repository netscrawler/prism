package auth

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/google/uuid"
)

// RateLimiter — скользящее окно по IP в памяти процесса.
type RateLimiter struct {
	*attemptWindow[netip.Prefix]

	perAddress bool
}

// TelegramLinkLimiter ограничивает попытки привязки по Telegram ID.
type TelegramLinkLimiter struct {
	*attemptWindow[int64]
}

// ConnectionCheckLimiter ограничивает проверки подключений по учётке.
type ConnectionCheckLimiter struct {
	*attemptWindow[uuid.UUID]
}

// PublicLinkLimiter ограничивает запуски по идентификатору публичной ссылки.
type PublicLinkLimiter struct {
	*attemptWindow[uuid.UUID]
}

type attemptWindow[K comparable] struct {
	// mu — мьютекс защиты изменяемого состояния.
	mu sync.Mutex
	// hits — времена попыток по ключу.
	hits map[K][]time.Time
	// limit — допустимое число попыток в окне.
	limit int
	// window — длительность окна подсчёта попыток.
	window time.Duration
	// now — источник текущего времени.
	now         func() time.Time
	lastCleanup time.Time
}

// NewRateLimiter — создаёт ограничитель числа попыток для одного IP-адреса.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		attemptWindow: newAttemptWindow[netip.Prefix](limit, window),
	}
}

// NewPublicIPLimiter считает до двадцати запросов за минуту на один IP-адрес.
func NewPublicIPLimiter() *RateLimiter {
	limiter := NewRateLimiter(20, time.Minute)

	limiter.perAddress = true

	return limiter
}

// NewTelegramLinkLimiter разрешает пять попыток привязки за скользящую минуту.
func NewTelegramLinkLimiter() *TelegramLinkLimiter {
	return &TelegramLinkLimiter{newAttemptWindow[int64](5, time.Minute)}
}

// NewConnectionCheckLimiter разрешает десять проверок за скользящую минуту.
func NewConnectionCheckLimiter() *ConnectionCheckLimiter {
	return &ConnectionCheckLimiter{newAttemptWindow[uuid.UUID](10, time.Minute)}
}

// NewPublicLinkLimiter разрешает десять запусков ссылки за скользящую минуту.
func NewPublicLinkLimiter() *PublicLinkLimiter {
	return &PublicLinkLimiter{newAttemptWindow[uuid.UUID](10, time.Minute)}
}

// Allow учитывает запуск, если окно ссылки ещё не заполнено.
func (rl *PublicLinkLimiter) Allow(id uuid.UUID) (bool, time.Duration) {
	return rl.allow(id)
}

func newAttemptWindow[K comparable](
	limit int,
	window time.Duration,
) *attemptWindow[K] {
	return &attemptWindow[K]{
		hits:   make(map[K][]time.Time),
		limit:  limit,
		window: window,
		now:    time.Now,
	}
}

// Allow учитывает попытку; отказанная попытка в окно не попадает.
func (rl *RateLimiter) Allow(ip netip.Addr) (bool, time.Duration) {
	// IPv6-клиенту обычно выдаётся /64, иначе он обходит лимит сменой адреса.
	var key netip.Prefix

	if ip.IsValid() {
		ip = ip.Unmap()

		bits := ip.BitLen()

		if !rl.perAddress {
			bits = min(bits, 64)
		}

		key = netip.PrefixFrom(ip, bits).Masked()
	}

	return rl.allow(key)
}

// Allow учитывает попытку привязки для указанного отправителя.
func (rl *TelegramLinkLimiter) Allow(telegramID int64) bool {
	ok, _ := rl.allow(telegramID)

	return ok
}

// Allow учитывает проверку для указанной учётки.
func (rl *ConnectionCheckLimiter) Allow(
	accountID uuid.UUID,
) (bool, time.Duration) {
	return rl.allow(accountID)
}

func (rl *attemptWindow[K]) allow(key K) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	if now.Sub(rl.lastCleanup) >= rl.window {
		rl.cleanup(now)
	}

	hits := rl.fresh(rl.hits[key], now)

	if len(hits) < rl.limit {
		rl.hits[key] = append(hits, now)

		return true, 0
	}

	rl.hits[key] = hits

	retry := (hits[0].Add(rl.window).Sub(now) + time.Second - 1).Truncate(
		time.Second,
	)

	return false, max(retry, time.Second)
}

// fresh — оставляет попытки, попадающие в текущее окно ограничения.
func (rl *attemptWindow[K]) fresh(hits []time.Time, now time.Time) []time.Time {
	cut := now.Add(-rl.window)

	i := 0
	for i < len(hits) && !hits[i].After(cut) {
		i++
	}

	return hits[i:]
}

// Cleanup удаляет ключи без свежих отметок.
func (rl *attemptWindow[K]) Cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.cleanup(rl.now())
}

func (rl *attemptWindow[K]) cleanup(now time.Time) {
	for key, hits := range rl.hits {
		if len(rl.fresh(hits, now)) == 0 {
			delete(rl.hits, key)
		}
	}

	rl.lastCleanup = now
}

// Run чистит карту раз в окно до отмены ctx.
func (rl *attemptWindow[K]) Run(ctx context.Context) {
	t := time.NewTicker(rl.window)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			rl.Cleanup()
		}
	}
}
