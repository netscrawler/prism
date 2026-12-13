package middlewares

import "log/slog"

// MW хранит зависимости HTTP-промежуточных обработчиков.
type MW struct {
	// log журнал событий обработчика.
	log *slog.Logger
	// maxBodySize хранит значение max body size.
	maxBodySize int64
}

// NewMiddleware создаёт набор HTTP-промежуточных обработчиков.
func NewMiddleware(log *slog.Logger, maxBodySize int64) *MW {
	return &MW{
		log:         log,
		maxBodySize: maxBodySize,
	}
}
