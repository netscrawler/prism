package dto

// TelegramLinkCode содержит одноразовый код и момент окончания его действия.
type TelegramLinkCode struct {
	// BotUsername — публичное имя бота без @, если известно.
	BotUsername string `json:"bot_username,omitempty"`
	// Code — значение для команды /link.
	Code string `json:"code"`
	// ExpiresAt — срок действия в UTC.
	ExpiresAt string `json:"expires_at"`
}
