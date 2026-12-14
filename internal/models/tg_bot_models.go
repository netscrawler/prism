package models

// ReportForTgLK содержит данные отчёта, показываемые в Telegram-боте личного кабинета.
type ReportForTgLK struct {
	// ID — прежнее поле протокола кнопок. Для отчётов v2 используется имя.
	ID int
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
