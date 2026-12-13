package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"support_bot/internal/config"
	"support_bot/internal/models"
	"support_bot/internal/postgres"
	"support_bot/internal/processor/lua"
	"support_bot/internal/service"
	"support_bot/internal/store"
)

// Команды ниже выбирают операцию управления ресурсами приложения.
const (
	// cmdCreate обозначает подкоманду создания ресурса.
	cmdCreate = "create"
)

// Ctl разбирает подкоманду управления данными приложения и подключениями.
func Ctl() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "Usage: %s ctl <command> [args]\n", os.Args[0])
		fmt.Fprintf(
			os.Stderr,
			"Commands: export, create, apply, validate, script, link, secret, user, connections\n",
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
	case "connections":
		err = connectionsCtl(os.Args[3:])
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

// exportReportsDslFromDB выгружает определения отчётов из БД в отдельные JSON-файлы.
func exportReportsDslFromDB(args []string) error {
	fs := flag.NewFlagSet("ctl export", flag.ContinueOnError)

	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	out := fs.String("out", "", "Путь к папке для сохранения отчетов")

	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := setupDB(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	mng := service.NewReportManager(
		store.NewReportStore(db.GetConn(), slog.Default()),
		service.NewReportValidation(),
		slog.Default(),
	)

	// Load может вернуть часть отчётов вместе с ошибкой: сохраняем собранные.
	reports, loadErr := mng.Load(ctx)

	fmt.Fprintf(os.Stdout, "Loaded %d reports from db\n", len(reports))

	for _, r := range reports {
		data, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			slog.Error(
				"Unable to marshal report",
				"report",
				r.Name,
				"error",
				err,
			)

			continue
		}

		fName := strings.ToLower(r.Name)
		rP := filepath.Join(*out, fName+".json")

		if err := os.MkdirAll(filepath.Dir(rP), 0o750); err != nil {
			return fmt.Errorf("create directory: %w", err)
		}

		if err := os.WriteFile(rP, data, 0o600); err != nil {
			slog.Error("Unable to save report", "path", rP, "error", err)

			continue
		}

		fmt.Fprintf(os.Stdout, "Saved report %s to %s\n", r.Name, rP)
	}

	if loadErr != nil {
		return fmt.Errorf("load reports from db: %w", loadErr)
	}

	return nil
}

// createReportDSLTemplate создаёт пример определения отчёта в файле или стандартном выводе.
func createReportDSLTemplate(args []string) error {
	fs := flag.NewFlagSet("ctl create", flag.ContinueOnError)

	out := fs.String("out", "", "Путь к файлу для сохранения шаблона")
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

	b, err := json.MarshalIndent(models.ReportExample, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal report example: %w", err)
	}

	_, err = wr.Write(b)
	if err != nil {
		return fmt.Errorf("write report example: %w", err)
	}

	return nil
}

// applyDSLs читает определения отчётов из файлов и сохраняет их в БД.
func applyDSLs(args []string) error {
	fs := flag.NewFlagSet("ctl apply", flag.ContinueOnError)

	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	dslsPath := fs.String("report", "", "Путь к файлу с отчетами")

	if err := fs.Parse(args); err != nil {
		return err
	}

	patterns := append([]string{}, fs.Args()...)
	if *dslsPath != "" {
		patterns = append([]string{*dslsPath}, patterns...)
	}

	if len(patterns) == 0 {
		return errors.New("no report path provided")
	}

	files, err := ResolveFiles(patterns...)
	if err != nil {
		return fmt.Errorf("resolve files: %w", err)
	}

	fmt.Fprintf(os.Stdout, "Seen %d files: %v\n", len(files), files)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := setupDB(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	mng := service.NewReportManager(
		store.NewReportStore(db.GetConn(), slog.Default()),
		service.NewReportValidation(),
		slog.Default(),
	)

	for _, f := range files {
		if filepath.Ext(f) != ".json" {
			fmt.Fprintf(os.Stderr, "Skipping file %s: not a JSON file\n", f)

			continue
		}

		file, err := os.ReadFile(f)
		if err != nil {
			slog.Error("Unable to read file", "path", f, "error", err)

			continue
		}

		fmt.Fprintf(os.Stdout, "Saving report %s\n", f)

		err = mng.Create(ctx, bytes.NewReader(file))
		if err != nil {
			slog.Error("Unable to save report to db", "path", f, "error", err)

			continue
		}

		fmt.Fprintf(os.Stdout, "Saved report %s\n", f)
	}

	return nil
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

// validateDSLs проверяет определения отчётов в указанных файлах.
func validateDSLs(args []string) error {
	fs := flag.NewFlagSet("ctl validate", flag.ContinueOnError)
	dslsPath := fs.String("report", "", "Путь к файлу с отчетами")

	if err := fs.Parse(args); err != nil {
		return err
	}

	patterns := append([]string{}, fs.Args()...)
	if *dslsPath != "" {
		patterns = append([]string{*dslsPath}, patterns...)
	}

	if len(patterns) == 0 {
		return errors.New("no report path provided")
	}

	files, err := ResolveFiles(patterns...)
	if err != nil {
		return fmt.Errorf("resolve files: %w", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	validator := service.NewReportValidation()

	for _, f := range files {
		if filepath.Ext(f) != ".json" {
			continue
		}

		file, err := os.ReadFile(f)
		if err != nil {
			slog.Error("Unable to read file", "path", f, "error", err)

			continue
		}

		var report models.Report

		if err := json.Unmarshal(file, &report); err != nil {
			return fmt.Errorf("unmarshal report %s: %w", f, err)
		}

		if err := validator.Validate(ctx, report); err != nil {
			return fmt.Errorf("validate report %s: %w", f, err)
		}

		fmt.Fprintf(os.Stdout, "Report %s is valid\n", f)
	}

	return nil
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

	mng := service.NewScriptManager(store.NewScriptStore(db.GetConn()))

	for _, f := range files {
		scriptName := filepath.Base(f)

		script, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(
				os.Stderr,
				"Unable to read script file %s: %v\n",
				f,
				err,
			)

			continue
		}

		err = mng.Save(ctx, scriptName, string(script))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read script file: %v\n", err)

			continue
		}

		fmt.Fprintf(os.Stdout, "Script %s saved successfully\n", scriptName)
	}

	return nil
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

	if _, err := wr.Write([]byte(lua.ExampleLuaPlugin)); err != nil {
		return fmt.Errorf("write script: %w", err)
	}

	return nil
}
