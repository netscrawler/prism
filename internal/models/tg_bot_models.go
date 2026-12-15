package models

import "github.com/google/uuid"

// ReportForTgLK содержит данные отчёта, показываемые в Telegram-боте личного кабинета.
type ReportForTgLK struct {
	ID         uuid.UUID
	Revision   int64
	UsesPeriod bool
	// Name — системное имя отчёта.
	Name string
	// Title — заголовок отчёта для пользователя.
	Title string
}

// LoadReportRPL содержит страницу списка отчётов для Telegram-бота.
type LoadReportRPL struct {
	// ReportsTotal — общее число отчётов.
	ReportsTotal int
	// PageCount — число страниц списка.
	PageCount int
	// CurrentPage — номер текущей страницы.
	CurrentPage int
	// Reports — отчёты текущей страницы.
	Reports []ReportForTgLK
}
