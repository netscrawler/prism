package logger

import (
	"io"
	"log/slog"
	"os"
)

// Setup настраивает глобальный журнал по конфигурации.
func Setup(logCfg LogConfig) (*slog.Logger, error) {
	mw, err := getWriters(logCfg)

	opts := getOpts(logCfg)

	log := getLogger(logCfg.Format, mw, opts)

	slog.SetDefault(log)

	return log, err
}

// getLogger создаёт обработчик slog с указанным форматом и выходом.
func getLogger(
	format string,
	writer io.Writer,
	opts *slog.HandlerOptions,
) *slog.Logger {
	if format == "json" {
		return slog.New(
			contextHandler{Handler: slog.NewJSONHandler(writer, opts)},
		)
	}

	return slog.New(
		contextHandler{Handler: slog.NewTextHandler(writer, opts)},
	)
}

// getOpts собирает параметры обработчика slog из конфигурации.
func getOpts(cfg LogConfig) *slog.HandlerOptions {
	var opts *slog.HandlerOptions

	switch cfg.Level {
	case debug:
		opts = &slog.HandlerOptions{Level: slog.LevelDebug}
	case test:
		opts = &slog.HandlerOptions{Level: slog.LevelDebug, AddSource: true}
	case prod:
		opts = &slog.HandlerOptions{Level: slog.LevelInfo}
	default:
		opts = &slog.HandlerOptions{Level: slog.LevelInfo}
	}

	if len(cfg.Exclude) > 0 {
		opts.ReplaceAttr = func(groups []string, a slog.Attr) slog.Attr {
			for _, e := range cfg.Exclude {
				if a.Key == e && len(groups) == 0 {
					return slog.Attr{}
				}
			}

			return a
		}
	}

	return opts
}

// getWriters открывает выходы журнала, заданные в конфигурации.
func getWriters(logCfg LogConfig) (io.Writer, error) {
	var writers []io.Writer

	var err error

	for _, form := range logCfg.Output {
		switch form {
		case logOutStdout:
			writers = append(writers, os.Stdout)
		case logOutStderr:
			writers = append(writers, os.Stderr)
		case logOutStdin:
			writers = append(writers, os.Stdin)
		case logOutFile:
			logFile, cErr := os.OpenFile(
				logCfg.File,
				os.O_CREATE|os.O_APPEND|os.O_WRONLY,
				0o600,
			)
			if cErr != nil {
				err = cErr
			}

			writers = append(writers, logFile)
		}
	}

	if len(writers) == 0 {
		writers = append(writers, os.Stdout)
	}

	return io.MultiWriter(writers...), err
}
