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
	"text/tabwriter"
	"time"

	"support_bot/internal/models"
	"support_bot/internal/store"
)

// linkStore определяет операции с публичными ссылками, используемые командой CLI.
type linkStore interface {
	// CreatePublicLink создаёт ссылку на отчёт и возвращает её публичный идентификатор.
	CreatePublicLink(
		ctx context.Context,
		reportName string,
		ttl time.Duration,
	) (string, error)
	// ListPublicLinks возвращает публичные ссылки указанного отчёта.
	ListPublicLinks(
		ctx context.Context,
		reportName string,
	) ([]models.PublicLink, error)
	// ExpirePublicLink отзывает ссылку и сообщает, была ли она активной.
	ExpirePublicLink(ctx context.Context, publicID string) (bool, error)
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

	return store.NewReportStore(
			db.GetConn(),
			slog.Default(),
		), func() {
			if err := db.Stop(ctx); err != nil {
				slog.ErrorContext(
					ctx,
					"stop link database",
					slog.Any("error", err),
				)
			}
		}, nil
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

	st, closeFn, err := open(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeFn()

	id, err := st.CreatePublicLink(ctx, *report, *ttl)
	if err != nil {
		return fmt.Errorf("create link: %w", err)
	}

	_, _ = fmt.Fprintf(w, "%s\n/api/v1/public/report/%s\n", id, id)

	return nil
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

	links, err := st.ListPublicLinks(ctx, *report)
	if err != nil {
		return fmt.Errorf("list links: %w", err)
	}

	now := time.Now()
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	_, _ = fmt.Fprintln(tw, "UUID\tОТЧЁТ\tСОЗДАНА\tИСТЕКАЕТ\tСОСТОЯНИЕ")

	for _, l := range links {
		expires, state := "-", "активна"
		if l.ExpiresAt != nil {
			expires = l.ExpiresAt.Format(time.RFC3339)
		}

		if !l.Active(now) {
			state = "истекла"
		}

		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\n",
			l.ID,
			l.Report,
			l.CreatedAt.Format(time.RFC3339),
			expires,
			state,
		)
	}

	return tw.Flush()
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

	st, closeFn, err := open(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeFn()

	revoked, err := st.ExpirePublicLink(ctx, fs.Arg(0))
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
