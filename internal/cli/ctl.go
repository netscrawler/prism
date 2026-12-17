package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"support_bot/internal/audit"
	"support_bot/internal/config"
	"support_bot/internal/postgres"
	"support_bot/internal/processor/lua"
	"support_bot/internal/service"
)

// Команды ниже выбирают операцию управления ресурсами приложения.
const (
	// cmdCreate обозначает подкоманду создания ресурса.
	cmdCreate = "create"
)

// Ctl разбирает подкоманду управления данными приложения.
func Ctl() {
	if len(os.Args) < 3 || os.Args[2] == "help" || os.Args[2] == "--help" {
		fmt.Fprintf(os.Stderr, "Usage: %s ctl <command> [args]\n", os.Args[0])
		fmt.Fprintf(
			os.Stderr,
			"Commands: export, create, apply, validate, script, link, secret, user, maintenance\n",
		)

		return
	}

	var err error

	switch os.Args[2] {
	case "export":
		err = exportReportsDslFromDB(os.Args[3:])
	case cmdCreate:
		err = createReportDSLTemplate(os.Args[3:])
	case "apply":
		err = applyDSLs(os.Args[3:])
	case "validate":
		err = validateDSLs(os.Args[3:])
	case "script":
		err = scriptCtl(os.Args[3:])
	case "link":
		err = linkCtl(os.Args[3:])
	case "secret":
		err = secretCtl(os.Args[3:])
	case "user":
		err = userCtl(os.Args[3:])
	case "maintenance":
		err = maintenanceCtl(os.Args[3:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown ctl command: %s\n", os.Args[2])
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// setupDB загружает конфигурацию и открывает соединение с PostgreSQL.
func setupDB(
	ctx context.Context,
	cfgPath string,
) (*postgres.DB, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	return openDB(ctx, cfg)
}

// openDB открывает соединение с PostgreSQL по переданной конфигурации.
func openDB(ctx context.Context, cfg *config.Config) (*postgres.DB, error) {
	db, err := postgres.New(ctx, cfg.Database, slog.Default())
	if err != nil {
		return nil, fmt.Errorf("create db connection: %w", err)
	}

	return db, nil
}

// closeDB закрывает соединение с БД и журналирует ошибку закрытия.
func closeDB(ctx context.Context, db *postgres.DB) {
	if err := db.Stop(ctx); err != nil {
		slog.Error("Unable to stop db", "error", err)
	}
}

// closeFile закрывает файл и журналирует ошибку закрытия.
func closeFile(f *os.File) {
	if err := f.Close(); err != nil {
		slog.Error("Unable to close file", "path", f.Name(), "error", err)
	}
}

// ResolveFiles разворачивает пути и шаблоны имён в список файлов определений отчётов.
func ResolveFiles(patterns ...string) ([]string, error) {
	var files []string

	for _, pattern := range patterns {
		if strings.ContainsAny(pattern, "*?[]") {
			matched, err := filepath.Glob(pattern)
			if err != nil {
				return nil, err
			}

			files = append(files, matched...)

			continue
		}

		files = append(files, pattern)
	}

	return files, nil
}

// scriptCtl разбирает подкоманды управления Lua-скриптами.
func scriptCtl(args []string) error {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "Usage: ctl script <command> [args]\n")
		fmt.Fprintf(os.Stderr, "Commands: create, save\n")

		return nil
	}

	switch args[0] {
	case cmdCreate:
		return createExampleScript(args[1:])
	case "save":
		return saveScript(args[1:])
	default:
		return fmt.Errorf("unknown script command: %s", args[0])
	}
}

// saveScript сохраняет Lua-скрипт из файла в БД.
func saveScript(args []string) error {
	fs := flag.NewFlagSet("ctl script save", flag.ContinueOnError)

	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	scriptPath := fs.String("script", "", "Путь к файлу скрипта")

	if err := fs.Parse(args); err != nil {
		return err
	}

	patterns := append([]string{}, fs.Args()...)
	if *scriptPath != "" {
		patterns = append([]string{*scriptPath}, patterns...)
	}

	if len(patterns) == 0 {
		return errors.New("no script path provided")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := setupDB(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	files, err := ResolveFiles(patterns...)
	if err != nil {
		return err
	}

	ctx = audit.WithActor(ctx, ctlActor())

	return saveScriptFiles(
		ctx,
		service.NewScriptManager(db.GetConn(), slog.Default()),
		files,
		os.Stdout,
	)
}

func saveScriptFiles(
	ctx context.Context,
	manager *service.ScriptManager,
	files []string,
	out io.Writer,
) error {
	var failures []error

	for _, file := range files {
		script, err := os.ReadFile(file)
		if err != nil {
			failures = append(
				failures,
				fmt.Errorf("read script file %s: %w", file, err),
			)

			continue
		}

		scriptName := filepath.Base(file)
		if err := manager.SaveFromCtl(
			ctx,
			scriptName,
			string(script),
		); err != nil {
			failures = append(
				failures,
				fmt.Errorf("save script %s: %w", scriptName, err),
			)

			continue
		}

		fmt.Fprintf(out, "Script %s saved successfully\n", scriptName)
	}

	return errors.Join(failures...)
}

// createExampleScript создаёт пример Lua-скрипта.
func createExampleScript(args []string) error {
	fs := flag.NewFlagSet("ctl script create", flag.ContinueOnError)

	out := fs.String("out", "", "Путь к файлу для сохранения скрипта")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var wr io.Writer

	if *out != "" {
		file, err := os.OpenFile(
			*out,
			os.O_CREATE|os.O_WRONLY|os.O_TRUNC,
			0o600,
		)
		if err != nil {
			return fmt.Errorf("create file: %w", err)
		}
		defer closeFile(file)

		wr = file
	} else {
		wr = os.Stdout
	}

	if _, err := wr.Write([]byte(lua.ExampleReportScript)); err != nil {
		return fmt.Errorf("write script: %w", err)
	}

	return nil
}
