package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"prism/internal/app"
	"prism/internal/config"
	"prism/internal/metrics"
	"prism/internal/pkg/logger"
	"prism/internal/runqueue"
	"prism/internal/status"

	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

// run запускает сервис либо выполняет обслуживание до открытия HTTP и запуска очереди.
func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к файлу конфигурации")
	restore := fs.Bool(
		"after-restore",
		false,
		"Обработать восстановленную БД и выйти",
	)

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if *restore {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()

		return app.AfterRestore(ctx, cfg.Database)
	}

	if validErr := cfg.Validate(); validErr != nil {
		return fmt.Errorf("validate config: %w", validErr)
	}

	log, err := logger.Setup(cfg.Log)
	if err != nil {
		return fmt.Errorf("setup logger: %w", err)
	}

	metrics.BuildInfo.WithLabelValues(Version, Commit).Set(1)

	log.Info(
		"starting with config",
		slog.Any("config", cfg),
		slog.GroupAttrs("app_info", slog.Any("version", Version),
			slog.Any("commit", Commit),
			slog.Any("BuildTime", BuildTime)),
	)

	fxApp := fx.New(
		app.Module,
		fx.Supply(cfg, log, status.BuildVersion(Version)),
		// Помимо обычного старта возможны две последовательные проверки по 10 секунд.
		fx.StartTimeout(fx.DefaultTimeout+20*time.Second),
		fx.StopTimeout(
			cfg.Jobs.ShutdownTimeout+runqueue.ShutdownCleanupTimeout+cfg.Timeout.Shutdown,
		),
		fx.WithLogger(func(log *slog.Logger) fxevent.Logger {
			return &fxevent.SlogLogger{Logger: log}
		}),
	)
	if err := fxApp.Err(); err != nil {
		// Приложение не дошло до старта, поэтому [fx.App.Stop] не запустил бы
		// зарегистрированные хуки остановки.
		return fmt.Errorf("create app: %w", err)
	}

	// [fx.App.Run] ждёт сигнала завершения; при ошибке стартового хука
	// библиотека завершает процесс, не возвращая ошибку из этой функции.
	fxApp.Run()

	return nil
}
