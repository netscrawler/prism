package appmetrica

import "time"

// ReportDataResponse описывает ответ API отчётов AppMetrica.
type ReportDataResponse struct {
	// Query повторяет параметры выполненного запроса.
	Query struct {
		// IDs содержит идентификаторы приложений, включённых в отчёт.
		IDs []int `json:"ids"`
		// Dimensions перечисляет запрошенные измерения.
		Dimensions []string `json:"dimensions"`
		// Metrics перечисляет запрошенные метрики.
		Metrics []string `json:"metrics"`
		// Sort перечисляет правила сортировки результата.
		Sort []string `json:"sort"`
		// Date1 задаёт начало запрошенного периода.
		Date1 string `json:"date1"`
		// Date2 задаёт конец запрошенного периода.
		Date2 string `json:"date2"`
		// Filters содержит применённые фильтры.
		Filters string `json:"filters"`
		// Limit задаёт максимальное число возвращённых строк.
		Limit int `json:"limit"`
		// Offset задаёт смещение первой возвращённой строки.
		Offset int `json:"offset"`
		// Group задаёт гранулярность группировки результата.
		Group string `json:"group"`
		// Currency задаёт валюту денежных метрик.
		Currency string `json:"currency"`
		// BenchmarksVersion задаёт версию набора сравнительных показателей.
		BenchmarksVersion string `json:"benchmarks_version"`
		// BenchmarksSubIndustry задаёт подотрасль сравнительных показателей.
		BenchmarksSubIndustry string `json:"benchmarks_sub_industry"`
		// PcaIntegerIntervals задаёт интервалы целочисленных атрибутов профиля.
		PcaIntegerIntervals string `json:"pca_integer_intervals"`
		// AutoGroupSize задаёт размер автоматической группировки.
		AutoGroupSize string `json:"auto_group_size"`
		// PcaIntervalsLength задаёт длину интервалов атрибутов профиля.
		PcaIntervalsLength string `json:"pca_intervals_length"`
		// InactivityWindow задаёт окно неактивности для атрибуции.
		InactivityWindow string `json:"inactivity_window"`
		// InstallationAttribution задаёт способ атрибуции установки.
		InstallationAttribution string `json:"installation_attribution"`
		// FunnelWindow задаёт временное окно воронки.
		FunnelWindow string `json:"funnel_window"`
		// EventAttribution задаёт способ атрибуции событий.
		EventAttribution string `json:"event_attribution"`
		// InappRevenueType задаёт тип выручки от покупок в приложении.
		InappRevenueType string `json:"inapp_revenue_type"`
		// Quantile задаёт квантиль для расчёта метрик.
		Quantile string `json:"quantile"`
		// From задаёт начало относительного периода.
		From string `json:"from"`
		// To задаёт конец относительного периода.
		To string `json:"to"`
		// FunnelPattern задаёт последовательность событий воронки.
		FunnelPattern string `json:"funnel_pattern"`
		// FunnelRestriction задаёт ограничения воронки.
		FunnelRestriction string `json:"funnel_restriction"`
		// ProfileAttributeID задаёт идентификатор атрибута профиля.
		ProfileAttributeID string `json:"profile_attribute_id"`
	} `json:"query"`
	// Data содержит строки измерений и метрик отчёта.
	Data []struct {
		// Dimensions содержит значения измерений одной строки.
		Dimensions []struct {
			// Name содержит отображаемое значение измерения.
			Name string `json:"name"`
			// Comment содержит дополнительное описание измерения.
			Comment any `json:"comment"`
		} `json:"dimensions"`
		// Metrics содержит значения метрик в порядке из Query.Metrics.
		Metrics []*float64 `json:"metrics"`
	} `json:"data"`
	// TotalRows содержит общее число строк отчёта.
	TotalRows int `json:"total_rows"`
	// TotalRowsRounded показывает, что число строк округлено.
	TotalRowsRounded bool `json:"total_rows_rounded"`
	// Sampled показывает, что отчёт построен по выборке данных.
	Sampled bool `json:"sampled"`
	// ContainsSensitiveData показывает наличие чувствительных данных в отчёте.
	ContainsSensitiveData bool `json:"contains_sensitive_data"`
	// SampleShare содержит долю данных, использованных в выборке.
	SampleShare float64 `json:"sample_share"`
	// SampleSize содержит размер выборки.
	SampleSize int `json:"sample_size"`
	// SampleSpace содержит размер генеральной совокупности выборки.
	SampleSpace int `json:"sample_space"`
	// DataLag содержит задержку поступления данных.
	DataLag int `json:"data_lag"`
	// Totals содержит итоговые значения запрошенных метрик.
	Totals []float64 `json:"totals"`
	// Min содержит минимальные значения запрошенных метрик.
	Min []float64 `json:"min"`
	// Max содержит максимальные значения запрошенных метрик.
	Max []float64 `json:"max"`
}

// GetMyApplicationResponse описывает ответ API со списком доступных приложений.
type GetMyApplicationResponse struct {
	// Applications содержит приложения, доступные авторизованному пользователю.
	Applications []struct {
		// Name содержит название приложения.
		Name string `json:"name"`
		// TimeZoneName содержит название часового пояса приложения.
		TimeZoneName string `json:"time_zone_name"`
		// OrganizationID содержит идентификатор организации владельца.
		OrganizationID int `json:"organization_id"`
		// HideAddress показывает, скрыт ли адрес приложения.
		HideAddress bool `json:"hide_address"`
		// GdprAgreementAccepted показывает принятие соглашения об обработке данных.
		GdprAgreementAccepted bool `json:"gdpr_agreement_accepted"`
		// Category содержит категорию приложения.
		Category int `json:"category,omitempty"`
		// UseUniversalLinks показывает использование универсальных ссылок.
		UseUniversalLinks bool `json:"use_universal_links"`
		// PartialExportEnabled показывает доступность частичного экспорта.
		PartialExportEnabled bool `json:"partial_export_enabled"`
		// RedownloadExclusionWindowSeconds задаёт период исключения повторных загрузок в секундах.
		RedownloadExclusionWindowSeconds int `json:"redownload_exclusion_window_seconds"`
		// RedownloadInactivityWindowSeconds задаёт окно неактивности для повторной загрузки в секундах.
		RedownloadInactivityWindowSeconds int `json:"redownload_inactivity_window_seconds"`
		// ReattributionEnabled показывает, разрешена ли повторная атрибуция.
		ReattributionEnabled bool `json:"reattribution_enabled"`
		// ReattributionInactivityWindowSeconds задаёт окно неактивности для повторной атрибуции.
		ReattributionInactivityWindowSeconds int `json:"reattribution_inactivity_window_seconds"`
		// ReengagementInactivityWindowSeconds задаёт окно неактивности для повторного вовлечения.
		ReengagementInactivityWindowSeconds int `json:"reengagement_inactivity_window_seconds"`
		// MetrikaCounters содержит связанные счётчики Яндекс Метрики.
		MetrikaCounters []any `json:"metrika_counters"`
		// ID содержит идентификатор приложения.
		ID int `json:"id"`
		// UID содержит уникальный идентификатор приложения.
		UID int `json:"uid"`
		// OwnerLogin содержит логин владельца приложения.
		OwnerLogin string `json:"owner_login"`
		// Permission содержит уровень доступа пользователя к приложению.
		Permission string `json:"permission"`
		// Features перечисляет доступные функции приложения.
		Features []string `json:"features"`
		// OrganizationFeatures перечисляет функции организации владельца.
		OrganizationFeatures []struct {
			// Name содержит название функции организации.
			Name string `json:"name"`
		} `json:"organization_features"`
		// VendorData показывает доступность данных поставщика.
		VendorData bool `json:"vendor_data"`
		// TimeZoneOffset содержит смещение часового пояса приложения.
		TimeZoneOffset int `json:"time_zone_offset"`
		// PermissionDate содержит дату выдачи разрешения.
		PermissionDate time.Time `json:"permission_date"`
		// CreateDate содержит дату создания приложения.
		CreateDate string `json:"create_date"`
	} `json:"applications"`
}

// SupportedApplications представляет приложение для списка доступных источников.
type SupportedApplications struct {
	// AppName содержит название приложения.
	AppName string
	// ID содержит идентификатор приложения.
	ID int
}
