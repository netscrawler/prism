// Package menu создаёт меню Telegram-бота.
package menu

import (
	"github.com/mymmrac/telego"
)

var (
	// ManageChats открывает меню управления чатами.
	ManageChats = telego.InlineKeyboardButton{
		Text:         "💬 Управление чатами",
		CallbackData: "manage_chats",
	}

	// ManageCron открывает меню управления рассылками.
	ManageCron = telego.InlineKeyboardButton{
		Text:         "🔄 Управление рассылками",
		CallbackData: "manage_cron",
	}

	// StartCron включает рассылки по расписанию.
	StartCron = telego.InlineKeyboardButton{
		Text:         "▶️ Запустить рассылки",
		CallbackData: "start_cron",
	}

	// StopCron останавливает рассылки по расписанию.
	StopCron = telego.InlineKeyboardButton{
		Text:         "⏹ Остановить рассылки",
		CallbackData: "stop_cron",
	}

	// ListChats открывает список зарегистрированных чатов.
	ListChats = telego.InlineKeyboardButton{
		Text:         "📋 Список чатов",
		CallbackData: "list_chats",
	}

	// RemoveChat открывает действие удаления чата.
	RemoveChat = telego.InlineKeyboardButton{
		Text:         "➖ Удалить чат",
		CallbackData: "remove_chat",
	}

	// Back возвращает в предыдущее меню.
	Back = telego.InlineKeyboardButton{
		Text:         "⬅️ Назад",
		CallbackData: "back",
	}

	// ShowReports открывает список отчётов пользователя.
	ShowReports = telego.InlineKeyboardButton{
		Text:         "📊 Выбрать отчёт",
		CallbackData: "reports_show_list",
	}

	// ShowReportsAdmin открывает список отчётов администратора.
	ShowReportsAdmin = telego.InlineKeyboardButton{
		Text:         "📊 Отчёты",
		CallbackData: "admin_reports_show_list",
	}
)

// BackMarkup содержит клавиатуру с единственной кнопкой возврата.
var BackMarkup = &telego.InlineKeyboardMarkup{
	InlineKeyboard: [][]telego.InlineKeyboardButton{
		{Back},
	},
}

var (
	// StartCommand задаёт команду входа в меню администратора.
	StartCommand = "/admin"
	// InfoCommand задаёт команду показа справки о боте.
	InfoCommand = "/info"
	// UserStart задаёт команду входа в меню пользователя.
	UserStart = "/start"
	// AddChat задаёт команду регистрации текущего чата.
	AddChat = "/add"
	// AddActiveChat задаёт команду подписки текущего чата на отчёты.
	AddActiveChat = "/sub"
)

// MsgHelloReport приглашает пользователя выбрать отчёт для запуска.
var MsgHelloReport = `Выберите отчёт из списка ниже. Я запущу его и отправлю результат в этот чат.`
