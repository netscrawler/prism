package service

import (
	"fmt"

	"support_bot/internal/models"
)

// Шаблоны ниже формируют уведомления о регистрации чата.
const (
	// addNewChatSuccessTemplate содержит шаблон сообщения об успешном добавлении чата.
	addNewChatSuccessTemplate = `Добавлен новый чат в рассылку: %s`
	// addNewChatErrorTemplate содержит шаблон сообщения об ошибке добавления чата.
	addNewChatErrorTemplate = `Ошибка добавления нового чата:
%s
Ошибка: %s`
)

// newAddNewChatSuccessTemplate разбирает шаблон сообщения об успешном добавлении чата.
func newAddNewChatSuccessTemplate(chat models.TgChatDTO) string {
	return fmt.Sprintf(addNewChatSuccessTemplate, chat.String())
}

// newAddNewChatErrorTemplate разбирает шаблон сообщения об ошибке добавления чата.
func newAddNewChatErrorTemplate(chat models.TgChatDTO, err error) string {
	return fmt.Sprintf(addNewChatErrorTemplate, chat.String(), err)
}
