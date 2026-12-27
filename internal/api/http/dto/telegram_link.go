package dto

// TelegramLinkCode содержит одноразовый код и момент окончания его действия.
type TelegramLinkCode struct {
	// BotAvailable сообщает, может ли клиент Telegram обрабатывать события.
	BotAvailable bool `json:"bot_available"`
	// BotUsername — публичное имя бота без @, если известно.
	BotUsername string `json:"bot_username,omitempty"`
	// Code — значение для команды /link.
	Code string `json:"code"`
	// ExpiresAt — срок действия в UTC.
	ExpiresAt string `json:"expires_at"`
}
