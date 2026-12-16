package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"text/tabwriter"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/service"

	"github.com/google/uuid"
)

// linkStore определяет операции с публичными ссылками, используемые командой CLI.
type linkStore interface {
	// CreatePublicLinkFromCLI возвращает ID управления и токен новой ссылки.
	CreatePublicLinkFromCLI(
		ctx context.Context,
		reportName string,
		expires *time.Time,
	) (uuid.UUID, string, error)
	// ListPublicLinksFromCLI возвращает метаданные публичных ссылок.
	ListPublicLinksFromCLI(
		ctx context.Context,
		reportName *string,
	) ([]sqlcgen.ListManagedPublicLinksRow, error)
	// RevokePublicLinkFromCLI отзывает ссылку и сообщает, был ли это первый отзыв.
	RevokePublicLinkFromCLI(ctx context.Context, id uuid.UUID) (bool, error)
}

type cliLinkStore struct {
	*service.ReportWriter
	*service.ReportReader
}

// openLinkStore подключает БД; возвращает store и функцию закрытия.
type openLinkStore func(ctx context.Context, cfgPath string) (linkStore, func(), error)

// openLinkStoreDB открывает хранилище публичных ссылок по конфигурации.
func openLinkStoreDB(
	ctx context.Context,
	cfgPath string,
) (linkStore, func(), error) {
	db, err := setupDB(ctx, cfgPath)
	if err != nil {
		return nil, nil, err
	}

	return &cliLinkStore{
		ReportWriter: service.NewReportWriter(db.GetConn(), slog.Default()),
		ReportReader: service.NewReportReader(db.GetConn()),
	}, func() { closeDB(ctx, db) }, nil
}

// linkCtl разбирает подкоманды создания, просмотра и отзыва публичных ссылок.
func linkCtl(args []string) error {
	if len(args) < 1 {
		_, _ = fmt.Fprintf(os.Stderr, "Usage: ctl link <command> [args]\n")
		_, _ = fmt.Fprintf(os.Stderr, "Commands: create, list, revoke\n")

		return nil
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	ctx = audit.WithActor(ctx, ctlActor())

	switch args[0] {
	case cmdCreate:
		return linkCreate(ctx, openLinkStoreDB, os.Stdout, args[1:])
	case "list":
		return linkList(ctx, openLinkStoreDB, os.Stdout, args[1:])
	case "revoke":
		return linkRevoke(ctx, openLinkStoreDB, os.Stdout, args[1:])
	default:
		return fmt.Errorf("unknown link command: %s", args[0])
	}
}

// linkCreate создаёт публичную ссылку на отчёт с заданным сроком действия.
func linkCreate(
	ctx context.Context,
	open openLinkStore,
	w io.Writer,
	args []string,
) error {
	fs := flag.NewFlagSet("ctl link create", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	report := fs.String("report", "", "Имя отчёта")
	ttl := fs.Duration(
		"ttl",
		0,
		"Срок жизни ссылки, например 168h (0 — бессрочно)",
	)

	if err := fs.Parse(args); err != nil {
		return err
	}

	if *report == "" {
		return errors.New("no report name provided")
	}

	if *ttl < 0 {
		return errors.New("link TTL must be non-negative")
	}

	st, closeFn, err := open(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeFn()

	var expires *time.Time

	if *ttl > 0 {
		expires = new(time.Now().Add(*ttl))
	}

	id, token, err := st.CreatePublicLinkFromCLI(ctx, *report, expires)
	if err != nil {
		return fmt.Errorf("create link: %w", err)
	}

	_, err = fmt.Fprintf(w, "%s\n/api/v1/public/report/%s\n", id, token)

	return err
}

// linkList выводит публичные ссылки на отчёты.
func linkList(
	ctx context.Context,
	open openLinkStore,
	w io.Writer,
	args []string,
) error {
	fs := flag.NewFlagSet("ctl link list", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	report := fs.String("report", "", "Фильтр по имени отчёта")

	if err := fs.Parse(args); err != nil {
		return err
	}

	st, closeFn, err := open(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeFn()

	var reportFilter *string

	if *report != "" {
		reportFilter = report
	}

	links, err := st.ListPublicLinksFromCLI(ctx, reportFilter)
	if err != nil {
		return fmt.Errorf("list links: %w", err)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	_, _ = fmt.Fprintln(tw, "UUID\tОТЧЁТ\tАВТОР\tСОЗДАНА\tИСТЕКАЕТ\tСОСТОЯНИЕ")

	for _, l := range links {
		expires, author := "-", "-"
		if l.ExpiresAt.Valid {
			expires = l.ExpiresAt.Time.Format(time.RFC3339)
		}

		if l.AuthorLogin != nil {
			author = cmp.Or(*l.AuthorLogin, "-")
		}

		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			uuid.UUID(l.ID.Bytes),
			l.ReportName,
			author,
			l.CreatedAt.Time.Format(time.RFC3339),
			expires,
			linkStatus(l.Status),
		)
	}

	return tw.Flush()
}

func linkStatus(status string) string {
	switch status {
	case "active":
		return "активна"
	case "expired":
		return "истекла"
	case "revoked":
		return "отозвана"
	case "inactive":
		return "неактивна"
	default:
		return status
	}
}

// linkRevoke отзывает публичную ссылку по идентификатору.
func linkRevoke(
	ctx context.Context,
	open openLinkStore,
	w io.Writer,
	args []string,
) error {
	fs := flag.NewFlagSet("ctl link revoke", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() != 1 {
		return errors.New("usage: ctl link revoke -config <path> <uuid>")
	}

	id, err := uuid.Parse(fs.Arg(0))
	if err != nil {
		return fmt.Errorf("parse link id: %w", err)
	}

	st, closeFn, err := open(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeFn()

	revoked, err := st.RevokePublicLinkFromCLI(ctx, id)
	switch {
	case errors.Is(err, models.ErrNotFound):
		return errors.New("link not found")
	case err != nil:
		return fmt.Errorf("revoke link: %w", err)
	case revoked:
		_, _ = fmt.Fprintln(w, "ссылка отозвана")
	default:
		_, _ = fmt.Fprintln(w, "ссылка уже неактивна")
	}

	return nil
}
