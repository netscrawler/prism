// Package menu создаёт меню Telegram-бота.
package menu

import (
	"github.com/mymmrac/telego"
)

var (
	// ManageUsers открывает меню управления пользователями.
	ManageUsers = telego.InlineKeyboardButton{
		Text:         "👥 Управление пользователями",
		CallbackData: "manage_users",
	}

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

	// ListUser открывает список пользователей.
	ListUser = telego.InlineKeyboardButton{
		Text:         "📋 Список пользователей",
		CallbackData: "list_user",
	}

	// AddUser открывает действие добавления пользователя.
	AddUser = telego.InlineKeyboardButton{
		Text:         "➕ Добавить пользователя",
		CallbackData: "add_user",
	}

	// RemoveUser открывает действие удаления пользователя.
	RemoveUser = telego.InlineKeyboardButton{
		Text:         "➖ Удалить пользователя",
		CallbackData: "remove_user",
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
	// RegisterCommand задаёт команду регистрации пользователя.
	RegisterCommand = "/register"
)

// MsgHelloReport приглашает пользователя выбрать отчёт для запуска.
var MsgHelloReport = `Выберите отчёт из списка ниже. Я запущу его и отправлю результат в этот чат.`
