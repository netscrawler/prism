package runlog

import "time"

const (
	// DefaultRetention задаёт срок хранения журнала без явной настройки.
	DefaultRetention = 365 * 24 * time.Hour
)

// Config задаёт срок хранения журнала запусков отчётов.
type Config struct {
	// Retention задаёт срок хранения записей журнала запусков.
	Retention time.Duration `comment:"Сколько хранить записи журнала запусков отчётов." env:"PRISM_RUNS_RETENTION" yaml:"retention"`
}

// AlertsConfig задаёт адрес доставки уведомлений о сбоях отчётов.
type AlertsConfig struct {
	// ChatID задаёт чат уведомлений; ноль выбирает рассылку администраторам.
	ChatID int64 `comment:"Чат для уведомлений о сбоях отчётов. Если 0 — уведомления уходят всем админам в личку." env:"PRISM_ALERTS_CHAT_ID" yaml:"chat_id"`
	// ThreadID задаёт тему в чате уведомлений.
	ThreadID int `comment:"Тема (thread) в чате уведомлений, необязательно." env:"PRISM_ALERTS_THREAD_ID" yaml:"thread_id"`
}
