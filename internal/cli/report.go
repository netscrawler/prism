package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"

	"support_bot/internal/audit"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/service"
	"support_bot/internal/store"
)

const (
	dslExample = `{
  "schema_version": 2,
  "name": "orders",
  "title": "Заказы",
  "evaluation": "true",
  "nodes": [
    {
      "id": "orders",
      "component": "src.postgres",
      "connection": "analytics",
      "properties": {"query": "select 1 as order_id"}
    },
    {
      "id": "report",
      "component": "snk.report",
      "inputs": ["orders"],
      "properties": {
        "title": "Заказы",
        "formats": ["csv"],
        "layout": {
          "page": {"orientation": "portrait"},
          "rows": [{"blocks": [{"id": "orders", "type": "table", "w": 12, "table": "orders"}]}]
        }
      }
    }
  ]
}
`
)

type cliReport struct {
	raw        []byte
	recipients []models.Recipient
	crons      []models.Cron
}

func readReportDSL(ctx context.Context, raw []byte) (cliReport, error) {
	doc, err := reportMembers(raw)
	if err != nil {
		return cliReport{}, err
	}

	var version int

	versionErr := jsonv2.Unmarshal(doc["schema_version"], &version)
	if versionErr != nil || version != dsl.Version {
		return cliReport{}, errors.New("schema_version must be 2")
	}

	var report cliReport

	if unpackErr := unpackReportEntities(
		doc,
		"recipients",
		&report.recipients,
		func(r models.Recipient) string { return r.Name },
	); unpackErr != nil {
		return cliReport{}, unpackErr
	}

	if unpackErr := unpackReportEntities(
		doc,
		"crons",
		&report.crons,
		func(c models.Cron) string { return c.Name },
	); unpackErr != nil {
		return cliReport{}, unpackErr
	}

	for i := range report.recipients {
		cfg := report.recipients[i].Config
		if len(cfg) == 0 || bytes.Equal(cfg, []byte("null")) {
			report.recipients[i].Config = []byte("{}")
		}
	}

	report.raw = raw
	if doc["recipients"] != nil || doc["crons"] != nil {
		report.raw, err = writeReportMembers(doc)
		if err != nil {
			return cliReport{}, err
		}
	}

	def, err := dsl.Parse(report.raw)
	if err != nil {
		return cliReport{}, err
	}

	result := dsl.Validate(report.raw, dsl.ValidationContext{})
	if !result.Valid {
		return cliReport{}, result.Fields[0]
	}

	shared := models.Report{
		Name: def.Name, Title: def.Title, Evaluation: def.Evaluation,
		DefaultPeriod: models.PeriodName(def.DefaultPeriod),
		Recipients:    report.recipients, Crons: report.crons,
	}
	if err := service.NewReportValidation().Validate(ctx, shared); err != nil {
		return cliReport{}, err
	}

	return report, nil
}

func reportMembers(raw []byte) (map[string]jsontext.Value, error) {
	var doc map[string]jsontext.Value

	if err := jsonv2.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("read DSL JSON: %w", err)
	}

	if doc == nil {
		return nil, errors.New("report DSL must be a JSON object")
	}

	return doc, nil
}

func unpackReportEntities[T any](
	doc map[string]jsontext.Value,
	field string,
	items *[]T,
	name func(T) string,
) error {
	raw, ok := doc[field]
	if !ok {
		return nil
	}

	if raw.Kind() != '[' {
		return fmt.Errorf("%s must be an array", field)
	}

	if err := jsonv2.Unmarshal(
		raw,
		items,
		jsonv2.RejectUnknownMembers(true),
	); err != nil {
		return fmt.Errorf("read %s: %w", field, err)
	}

	names := make([]string, len(*items))
	for i, item := range *items {
		names[i] = name(item)
	}

	return setReportMember(doc, field, names)
}

func exportReportDSL(report models.Report) ([]byte, error) {
	doc, err := reportMembers(report.DSL)
	if err != nil {
		return nil, err
	}

	if err := setReportMember(
		doc,
		"recipients",
		report.Recipients,
	); err != nil {
		return nil, err
	}

	if err := setReportMember(doc, "crons", report.Crons); err != nil {
		return nil, err
	}

	return writeReportMembers(doc)
}

func setReportMember(
	doc map[string]jsontext.Value,
	field string,
	value any,
) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode %s: %w", field, err)
	}

	if bytes.Equal(raw, []byte("null")) {
		raw = []byte("[]")
	}

	doc[field] = raw

	return nil
}

func writeReportMembers(doc map[string]jsontext.Value) ([]byte, error) {
	var data bytes.Buffer

	data.WriteByte('{')

	for i, field := range slices.Sorted(maps.Keys(doc)) {
		if i > 0 {
			data.WriteByte(',')
		}

		encoded, err := jsontext.AppendQuote(nil, field)
		if err != nil {
			return nil, fmt.Errorf("encode DSL member name: %w", err)
		}

		data.Write(encoded)
		data.WriteByte(':')
		data.Write(doc[field])
	}

	data.WriteString("}\n")

	return data.Bytes(), nil
}

func reportConnectionProvider(
	ctx context.Context,
	cfg *config.Config,
	q *sqlcgen.Queries,
) (*connection.Source, error) {
	var cipher *secret.Cipher

	if cfg.Secrets.Key != "" {
		var err error

		cipher, err = secret.NewCipher(cfg.Secrets.Key.Value())
		if err != nil {
			return nil, fmt.Errorf("load connection cipher: %w", err)
		}
	}

	return connection.NewProvider(
		ctx,
		cfg.ConnectionEntries(),
		q,
		cipher,
		slog.Default(),
	)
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

	reportsStore := store.NewReportStore(db.GetConn(), slog.Default())

	// Load может вернуть часть отчётов вместе с ошибкой: сохраняем собранные.
	reports, loadErr := reportsStore.Load(ctx)

	fmt.Fprintf(os.Stdout, "Loaded %d reports from db\n", len(reports))

	for _, r := range reports {
		data, err := exportReportDSL(r)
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

		rP := filepath.Join(*out, r.Name+".json")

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

	_, err := io.WriteString(wr, dslExample)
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

	patterns := fs.Args()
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

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	provider, err := reportConnectionProvider(
		ctx,
		cfg,
		sqlcgen.New(db.GetConn()),
	)
	if err != nil {
		return err
	}

	writer := service.NewReportWriter(db.GetConn(), provider, slog.Default())

	ctx = audit.WithActor(ctx, ctlActor())

	return applyReportFiles(ctx, writer, files, os.Stdout)
}

func applyReportFiles(
	ctx context.Context,
	writer *service.ReportWriter,
	files []string,
	out io.Writer,
) error {
	var failures []error

	for _, f := range files {
		if filepath.Ext(f) != ".json" {
			fmt.Fprintf(out, "Skipping file %s: not a JSON file\n", f)

			continue
		}

		err := applyReportFile(ctx, writer, f)
		if err != nil {
			failures = append(
				failures,
				fmt.Errorf("save report %s: %w", f, err),
			)

			continue
		}

		fmt.Fprintf(
			out,
			"Отчёт %s сохранён выключенным. Включите его через ЛК.\n",
			f,
		)
	}

	return errors.Join(failures...)
}

func applyReportFile(
	ctx context.Context,
	writer *service.ReportWriter,
	file string,
) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}

	report, err := readReportDSL(ctx, raw)
	if err != nil {
		return err
	}

	doc, err := reportMembers(report.raw)
	if err != nil {
		return err
	}

	doc["active"] = jsontext.Value("false")

	raw, err = writeReportMembers(doc)
	if err != nil {
		return err
	}

	return writer.Import(ctx, raw, report.recipients, report.crons)
}

// validateDSLs проверяет определения отчётов в указанных файлах.
func validateDSLs(args []string) error {
	fs := flag.NewFlagSet("ctl validate", flag.ContinueOnError)
	dslsPath := fs.String("report", "", "Путь к файлу с отчетами")

	if err := fs.Parse(args); err != nil {
		return err
	}

	patterns := fs.Args()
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

	for _, f := range files {
		if filepath.Ext(f) != ".json" {
			continue
		}

		file, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("read report %s: %w", f, err)
		}

		if _, err := readReportDSL(ctx, file); err != nil {
			return fmt.Errorf("validate report %s: %w", f, err)
		}

		fmt.Fprintf(os.Stdout, "Report %s is valid\n", f)
	}

	return nil
}
