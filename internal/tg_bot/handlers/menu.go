package handlers

import "github.com/mymmrac/telego"

// Значения callback связывают кнопки с маршрутами и метками метрик.
// Их используют и клавиатуры в ранее отправленных сообщениях.
const (
	// AdminBack возвращает администратора в главное меню.
	AdminBack = "back"
	// ManageChats открывает управление чатами.
	ManageChats = "manage_chats"
	// ManageCron открывает управление расписаниями.
	ManageCron = "manage_cron"
	// UserReports открывает выбор отчёта для запуска.
	UserReports = "reports_show_list"
	// AdminReports открывает список отчётов администратора.
	AdminReports = "admin_reports_show_list"
)

// Сообщения меню и навигации.
const (
	// msgBack задаёт текст кнопки возврата.
	msgBack = "⬅️ Назад"
	// msgBackMenu задаёт текст возврата в меню.
	msgBackMenu = "🔙 Назад"
	// msgNoPage задаёт сообщение об отсутствующей странице.
	msgNoPage = "Не удалось определить страницу"
	// msgHelloReport приглашает пользователя выбрать отчёт для запуска.
	msgHelloReport = `Выберите отчёт из списка ниже. Я запущу его и отправлю результат в этот чат.`
)

var (
	// manageChatsButton открывает меню управления чатами.
	manageChatsButton = telego.InlineKeyboardButton{
		Text:         "💬 Управление чатами",
		CallbackData: ManageChats,
	}

	// manageCronButton открывает меню управления рассылками.
	manageCronButton = telego.InlineKeyboardButton{
		Text:         "🔄 Управление рассылками",
		CallbackData: ManageCron,
	}

	// backButton возвращает в предыдущее меню.
	backButton = telego.InlineKeyboardButton{
		Text:         msgBack,
		CallbackData: AdminBack,
	}

	// showReportsButton открывает список отчётов пользователя.
	showReportsButton = telego.InlineKeyboardButton{
		Text:         "📊 Выбрать отчёт",
		CallbackData: UserReports,
	}

	// showReportsAdminButton открывает список отчётов администратора.
	showReportsAdminButton = telego.InlineKeyboardButton{
		Text:         "📊 Отчёты",
		CallbackData: AdminReports,
	}
)

// backMarkup содержит клавиатуру с единственной кнопкой возврата.
var backMarkup = &telego.InlineKeyboardMarkup{
	InlineKeyboard: [][]telego.InlineKeyboardButton{
		{backButton},
	},
}
