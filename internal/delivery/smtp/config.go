package smtp

import "prism/internal/pkg/secret"

// Config хранит настройки подключения и доставки.
type Config struct {
	// Host задаёт адрес SMTP-сервера.
	Host string `comment:"Хост SMTP-сервера.\nПримеры:\n smtp.gmail.com\n smtp.yandex.ru" env:"PRISM_SMTP_SERV" yaml:"host"`
	// Port задаёт порт SMTP-сервера.
	Port string `comment:"Порт SMTP-сервера.\nЧасто используемые:\n 465 — SMTPS (SSL)\n 587 — STARTTLS" env:"PRISM_SMTP_PORT" yaml:"port"`
	// Email задаёт адрес и учётную запись отправителя.
	Email string `comment:"Email-адрес учетной записи,\nот имени которой будут отправляться письма.\nЭтот адрес используется в поле From." env:"PRISM_SMTP_EMAIL" yaml:"email"`
	// Password задаёт пароль учётной записи отправителя.
	Password secret.String `comment:"Пароль от email-учетной записи.\nОбычно это пароль приложения, а не основной пароль аккаунта." env:"PRISM_SMTP_PASSWORD" yaml:"password"`
}
