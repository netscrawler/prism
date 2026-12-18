// Package metrics обслуживает метрики Prometheus и внутренние проверки состояния.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Имена label'ов.
const (
	// lType — тип операции или источника в метках метрики.
	lType = "type"
	// lKind — вид запуска отчёта.
	lKind = "kind"
	// lReason — причина сбоя в метках метрики.
	lReason = "reason"
	// lOp — имя операции в метках метрики.
	lOp = "op"
	// lStatus — статус операции в метках метрики.
	lStatus = "status"
	// lCode — код результата или ошибки в метках метрики.
	lCode = "code"
	// lEvent — событие запуска в метках уведомлений.
	lEvent = "event"
	// lComponent — имя компонента из реестра.
	lComponent = "component"
)

// runBuckets задаёт границы гистограмм длительности в секундах.
var runBuckets = []float64{0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600}

var (
	// ReportRuns измеряет число запусков отчётов по виду и статусу.
	ReportRuns = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_report_runs_total",
		Help: "Число запусков отчётов по виду и статусу.",
	}, []string{lKind, lStatus})

	// ReportRunDuration измеряет длительность запуска отчёта по виду.
	ReportRunDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "prism_report_run_duration_seconds",
		Help:    "Длительность запуска отчёта по виду.",
		Buckets: runBuckets,
	}, []string{lKind})

	// ReportGenerationDuration измеряет время формирования отчёта до доставки.
	ReportGenerationDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "prism_report_generation_duration_seconds",
			Help:    "Длительность формирования отчёта по виду запуска.",
			Buckets: runBuckets,
		},
		[]string{lKind},
	)

	// CollectorDuration измеряет длительность сбора по компоненту источника.
	CollectorDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "prism_collector_duration_seconds",
		Help:    "Длительность сбора данных по компоненту источника.",
		Buckets: runBuckets,
	}, []string{lComponent})

	// CollectorErrors считает ошибки сбора по компоненту источника и причине.
	CollectorErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_collector_errors_total",
		Help: "Число ошибок сбора данных по компоненту источника и причине.",
	}, []string{lComponent, lReason})

	// NodeDuration измеряет длительность исполнения узла графа.
	NodeDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "prism_node_duration_seconds",
		Help:    "Длительность исполнения узла графа.",
		Buckets: prometheus.ExponentialBuckets(0.005, 2, 17),
	}, []string{lComponent})

	// NodeErrors считает ошибки исполнения узла графа по стабильному коду.
	NodeErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_node_errors_total",
		Help: "Ошибки исполнения узлов графа.",
	}, []string{lComponent, lCode})

	// DeliveryRetries измеряет число повторов доставки по операции.
	DeliveryRetries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_delivery_retries_total",
		Help: "Число повторных попыток доставки по операции.",
	}, []string{lOp})

	// DeliveryFailures измеряет число неудачных доставок по операции и причине.
	DeliveryFailures = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_delivery_failures_total",
		Help: "Число неудачных доставок по операции и причине.",
	}, []string{lOp, lReason})

	// DeliverySent измеряет число успешных доставок по операции.
	DeliverySent = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_delivery_sent_total",
		Help: "Число успешных доставок по операции.",
	}, []string{lOp})

	// DeliveryDuration измеряет длительность доставки по операции.
	DeliveryDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "prism_delivery_duration_seconds",
		Help:    "Длительность доставки по операции.",
		Buckets: runBuckets,
	}, []string{lOp})

	// DeliveryRecipient измеряет число доставок адресатам по каналу, статусу и причине.
	DeliveryRecipient = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_delivery_recipient_total",
		Help: "Число доставок получателям по каналу, статусу и причине.",
	}, []string{"channel", lStatus, lReason})

	// SourceHTTPRetries измеряет число повторных HTTP-запросов к источникам.
	SourceHTTPRetries = promauto.NewCounter(prometheus.CounterOpts{
		Name: "prism_source_http_retries_total",
		Help: "Число повторных HTTP-запросов к источникам.",
	})

	// SourceHTTPFailures измеряет число неудачных HTTP-запросов к источникам.
	SourceHTTPFailures = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_source_http_failures_total",
		Help: "Число неудачных HTTP-запросов к источникам по причине.",
	}, []string{lReason})

	// HTTPRequests измеряет число входящих HTTP-запросов по маршруту и коду ответа.
	HTTPRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_http_requests_total",
		Help: "Число входящих HTTP-запросов по маршруту и коду ответа.",
	}, []string{"route", lCode})

	// HTTPRequestDuration измеряет длительность обработки входящих HTTP-запросов.
	HTTPRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "prism_http_request_duration_seconds",
		Help: "Длительность обработки входящих HTTP-запросов по маршруту.",
	}, []string{"route"})

	// LoginAttempts считает проверки входа в ЛК по источнику и результату.
	LoginAttempts = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_login_attempts_total",
		Help: "Число проверок входа в ЛК по источнику и результату.",
	}, []string{"source", "result"})

	// BotUpdates измеряет число обработанных обновлений бота.
	BotUpdates = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_bot_updates_total",
		Help: "Число обработанных обновлений бота по типу, команде и статусу.",
	}, []string{lType, "command", lStatus})

	// BotUpdateDuration измеряет длительность обработки обновлений бота.
	BotUpdateDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "prism_bot_update_duration_seconds",
		Help: "Длительность обработки обновления бота по типу.",
	}, []string{lType})

	// AdminNotifyUndelivered считает уведомления без подходящих администраторов.
	AdminNotifyUndelivered = promauto.NewCounter(prometheus.CounterOpts{
		Name: "prism_admin_notify_undelivered_total",
		Help: "Число административных уведомлений Telegram без подходящих адресатов.",
	})

	// LuaDuration измеряет длительность выполнения Lua-скриптов.
	LuaDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "prism_lua_duration_seconds",
		Help: "Длительность выполнения Lua-скрипта.",
	}, []string{"script"})

	// LuaErrors измеряет число ошибок Lua-скриптов по причине.
	LuaErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_lua_errors_total",
		Help: "Число ошибок выполнения Lua-скриптов по скрипту и причине.",
	}, []string{"script", lReason})

	// SchedulerRunning измеряет признак работающего планировщика.
	SchedulerRunning = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "prism_scheduler_running",
		Help: "1, если планировщик запущен.",
	})

	// SchedulerApplyDelay измеряет время от записи ревизии до применения расписания.
	SchedulerApplyDelay = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "prism_scheduler_apply_delay_seconds",
		Help: "Задержка применения желаемой ревизии расписания.",
	})

	// SchedulerApplyErrors измеряет число ошибок применения расписания.
	SchedulerApplyErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_scheduler_apply_errors_total",
		Help: "Число ошибок применения расписания по коду.",
	}, []string{lCode})

	// BuildInfo публикует версию и коммит исполняемого файла.
	BuildInfo = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "prism_build_info",
		Help: "Версия и коммит сборки.",
	}, []string{"version", "commit"})
)
