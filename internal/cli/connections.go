package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"reflect"

	"support_bot/internal/audit"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/postgres"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// connectionImportError содержит безопасное для вывода описание без параметров запроса.
type connectionImportError string

func (err connectionImportError) Error() string { return string(err) }

func connectionsCtl(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(
			os.Stderr,
			"Usage: ctl connections import [-config config.yaml]",
		)

		return nil
	}

	if args[0] != "import" {
		return errors.New("unknown connections command")
	}

	fs := flag.NewFlagSet("ctl connections import", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")

	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}

		return err
	}

	if fs.NArg() != 0 {
		return errors.New(
			"ctl connections import does not take positional arguments",
		)
	}

	if *cfgPath != "" {
		if _, err := os.Stat(*cfgPath); err != nil {
			return errors.New("cannot access the specified -config file")
		}
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return errors.New("load configuration for connection import failed")
	}

	var cipher *secret.Cipher

	if cfg.Secrets.Key != "" {
		cipher, err = secret.NewCipher(cfg.Secrets.Key.Value())
		if err != nil {
			return errors.New("SECRETS_KEY must be base64 for a 32-byte key")
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := postgres.New(ctx, cfg.Database, slog.New(slog.DiscardHandler))
	if err != nil {
		return errors.New("open database for connection import failed")
	}
	defer closeDB(ctx, db)

	actor := "ctl"
	if u, lookupErr := user.Current(); lookupErr == nil {
		actor = u.Username
	}

	imported, err := importConnections(
		ctx,
		db.GetConn(),
		cipher,
		cfg.ConnectionEntries(),
		actor,
	)
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stdout, "Imported %d connections\n", imported)

	return nil
}

func importConnections(
	ctx context.Context,
	pool txPool,
	cipher *secret.Cipher,
	entries []connection.Entry,
	actor string,
) (int, error) {
	ctx = audit.WithActor(ctx, audit.Actor{
		Login: actor, Method: audit.MethodCtl, OpID: uuid.New().String(),
	})

	imported := 0

	err := store.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		if err := q.LockConnectionImport(ctx); err != nil {
			return connectionImportError("lock connection import failed")
		}

		dst := connection.NewStore(q, cipher)
		for _, entry := range entries {
			created, err := importConnection(ctx, q, dst, entry, actor)
			if err != nil {
				return err
			}

			if created {
				imported++
			}
		}

		return nil
	})
	if err != nil {
		if safeErr, ok := errors.AsType[connectionImportError](err); ok {
			return 0, safeErr
		}

		if errors.Is(err, connection.ErrNoSecretsKey) {
			return 0, connection.ErrNoSecretsKey
		}

		return 0, errors.New("connection import transaction failed")
	}

	return imported, nil
}

func importConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	dst *connection.Store,
	entry connection.Entry,
	actor string,
) (bool, error) {
	current, err := dst.Get(ctx, entry.Kind, entry.Name)
	switch {
	case err == nil:
		if reflect.DeepEqual(current.Config, entry.Config) {
			return false, nil
		}

		return false, connectionImportError(fmt.Sprintf(
			"%s connection %q already exists with different settings",
			entry.Kind, entry.Name,
		))

	case errors.Is(err, connection.ErrNoSecretsKey):
		return false, connection.ErrNoSecretsKey
	case !errors.Is(err, pgx.ErrNoRows):
		return false, connectionImportError(fmt.Sprintf(
			"read existing %s connection %q failed", entry.Kind, entry.Name,
		))
	}

	_, err = dst.Insert(
		ctx,
		entry.Kind,
		entry.Name,
		entry.Config,
		connection.Actor{Login: actor},
	)
	if errors.Is(err, connection.ErrNoSecretsKey) {
		return false, connection.ErrNoSecretsKey
	}

	if errors.Is(err, connection.ErrUnsafeProperties) {
		return false, connectionImportError(fmt.Sprintf(
			"save %s connection %q: %v", entry.Kind, entry.Name, err,
		))
	}

	if err != nil {
		return false, connectionImportError(fmt.Sprintf(
			"save %s connection %q failed", entry.Kind, entry.Name,
		))
	}

	if err := audit.Write(ctx, q, audit.Event{
		Action:     "connection.import",
		ObjectType: "connection",
		ObjectKey:  string(entry.Kind) + ":" + entry.Name,
		Result:     audit.ResultSuccess,
	}); err != nil {
		return false, connectionImportError(fmt.Sprintf(
			"write audit for %s connection %q failed", entry.Kind, entry.Name,
		))
	}

	return true, nil
}
