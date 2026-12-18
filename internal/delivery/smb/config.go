package smb

import "prism/internal/pkg/secret"

// Config хранит настройки подключения и доставки.
type Config struct {
	// Address задаёт адрес SMB-сервера с портом.
	Address string `comment:"Адрес SMB-сервера в формате: host:port\nПример:192.168.1.10:445" env:"PRISM_SMB_ADDRESS" yaml:"address"`
	// User задаёт имя учётной записи SMB.
	User string `comment:"Имя пользователя для аутентификации на SMB-сервере." env:"PRISM_SMB_USER" yaml:"user"`
	// Password задаёт пароль учётной записи SMB.
	Password secret.String `comment:"Пароль пользователя для подключения к SMB-серверу." env:"PRISM_SMB_PASSWORD" yaml:"password"`
	// Domain задаёт домен Windows или рабочую группу.
	Domain string `comment:"Домен Windows / рабочая группа.\nОбычно: WORKGROUP.\nМожет быть пустым, если домен не используется." env:"PRISM_SMB_DOMAIN" yaml:"domain"`
	// Share задаёт имя сетевой папки SMB.
	Share string `comment:"Share — имя сетевой SMB-шары" env:"PRISM_SMB_SHARE" yaml:"share"`
	// Active включает подключение к SMB-серверу.
	Active bool `comment:"Active — включает использование SMB.\nЕсли false, подключение к SMB не выполняется" env:"PRISM_SMB_ACTIVE" yaml:"active"`
}
