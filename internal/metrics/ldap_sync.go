package metrics

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// ldapSyncLastSuccess хранит время завершения последнего успешного цикла.
	ldapSyncLastSuccess atomic.Pointer[time.Time]

	// Возраст успешной LDAP-проверки вычисляется при скрейпе.
	_ = promauto.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "prism_ldap_sync_last_success_age_seconds",
		Help: "Возраст последнего успешного непустого цикла синхронизации LDAP в секундах.",
	}, func() float64 {
		if completed := ldapSyncLastSuccess.Load(); completed != nil {
			return max(0, time.Since(*completed).Seconds())
		}

		return math.NaN()
	})

	// ldapSyncErrors считает ошибки синхронизации по фиксированным категориям.
	ldapSyncErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "prism_ldap_sync_errors_total",
		Help: "Число ошибок синхронизации LDAP по категории.",
	}, []string{"category"})

	// ldapSyncDirectoryErrors считает ошибки работы с AD.
	ldapSyncDirectoryErrors = ldapSyncErrors.WithLabelValues("directory")
	// ldapSyncDatabaseErrors считает ошибки чтения и записи в БД.
	ldapSyncDatabaseErrors = ldapSyncErrors.WithLabelValues("database")
)

// RecordLDAPSyncSuccess фиксирует завершение успешного цикла с кандидатами.
func RecordLDAPSyncSuccess(completed time.Time) {
	ldapSyncLastSuccess.Store(&completed)
}

// RecordLDAPSyncErrors добавляет ошибки AD и БД без меток учётных записей.
func RecordLDAPSyncErrors(directory, database int64) {
	ldapSyncDirectoryErrors.Add(float64(directory))
	ldapSyncDatabaseErrors.Add(float64(database))
}
