// Package main запускает основное приложение и его команды.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

var (
	// Version содержит версию бинарника, подставляемую при сборке.
	Version = "v0.0.0"
	// Commit содержит хеш коммита, подставляемый при сборке.
	Commit = "unknown"
	// BuildTime содержит время сборки бинарника.
	BuildTime = "unknown"
)

func main() {
	err := execute(os.Args[1:])
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func execute(args []string) error {
	if len(args) == 0 {
		return run(nil)
	}

	switch args[0] {
	case "run":
		return run(args[1:])
	case "config":
		return configure(args[1:])
	case "help", "-h", "--help":
		fmt.Fprintf(os.Stderr, usage, os.Args[0])
	case "version":
		fmt.Fprintf(
			os.Stdout,
			"Version: %s\nCommit: %s\nBuildTime: %s\nRuntime: %s",
			Version,
			Commit,
			BuildTime,
			runtime.Version(),
		)

	case "ctl":
		return errors.New(
			"команда ctl удалена. Управляйте данными через веб-API /api/v1",
		)

	default:
		if strings.HasPrefix(args[0], "-") {
			return run(args)
		}

		return fmt.Errorf(
			"unknown command %q. Use %s help",
			args[0],
			os.Args[0],
		)
	}

	return nil
}

const (
	usage = `Prism

  %[1]s [run] [-config путь]             Запустить сервис
  %[1]s run --after-restore [-config путь]
                                         Обработать восстановленную БД и выйти
  %[1]s config validate [-config путь]  Проверить настройки
  %[1]s config update -config путь      Обновить файл настроек
  %[1]s config create [-format yaml|env] [-out путь]
                                         Создать пример настроек
  %[1]s version                         Показать версию
  %[1]s help                            Показать справку

Без -config запуск и проверка используют PRISM_CONFIG_PATH, затем ./config.yaml
или переменные PRISM_*. На пустой БД задайте PRISM_BOOTSTRAP_ADMIN_PASSWORD
для первого запуска кабинета.
Отчёты и другие данные доступны через веб-API /api/v1.
`
)
