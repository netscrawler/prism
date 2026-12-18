package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// AlertsSent считает отправленные уведомления по правилам.
	AlertsSent = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_alerts_sent_total",
		Help: "Число отправленных уведомлений по правилам.",
	}, []string{lEvent})

	// AlertsSuppressed считает уведомления, подавленные cooldown.
	AlertsSuppressed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_alerts_suppressed_total",
		Help: "Число уведомлений, подавленных на время cooldown.",
	}, []string{lEvent})

	// AlertsFailed считает неудачные попытки доставки уведомлений.
	AlertsFailed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_alerts_failed_total",
		Help: "Число неудачных попыток доставки уведомлений.",
	}, []string{lEvent})
)
