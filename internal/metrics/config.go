package metrics

// Config задаёт запуск и адрес сервера метрик и проверки состояния.
type Config struct {
	// Enabled разрешает сервер метрик и проверки состояния.
	Enabled bool `comment:"Enable /metrics and /healthz server" env:"METRICS_ENABLED" yaml:"enabled"`
	// Addr — адрес прослушивания сервера метрик.
	Addr string `comment:"Metrics and healthz server address" env:"METRICS_ADDR" env-default:"127.0.0.1:9090" yaml:"addr"`
}
