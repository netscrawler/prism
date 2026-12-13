package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"strings"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/term"
)

// txPool позволяет начинать транзакции создания учётных записей.
type txPool interface {
	// Begin начинает транзакцию для атомарного создания учётной записи и записи аудита.
	Begin(context.Context) (pgx.Tx, error)
}

// accountView — снимок учётки для аудита; без пароля и хеша.
type accountView struct {
	// Login содержит логин учётной записи.
	Login string `json:"login"`
	// Role содержит роль учётной записи.
	Role string `json:"role"`
	// Source указывает происхождение учётной записи.
	Source string `json:"source"`
	// MustChangePassword требует сменить пароль при следующем входе.
	MustChangePassword bool `json:"must_change_password"`
}

// userCtl разбирает подкоманды управления учётными записями.
func userCtl(args []string) error {
	if len(args) < 1 || args[0] != cmdCreate {
		fmt.Fprintf(
			os.Stderr,
			"Usage: ctl user create --login <login> --role <admin|editor|viewer>\n",
		)

		return errors.New("unknown user command")
	}

	fs := flag.NewFlagSet("ctl user create", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к конфигурационному файлу")
	login := fs.String("login", "", "Логин")
	role := fs.String("role", "", "Роль: admin, editor, viewer")
	name := fs.String("name", "", "ФИО")
	email := fs.String("email", "", "E-mail")

	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	p := accountParams{Login: *login, Role: *role, Name: *name, Email: *email}
	if err := p.validate(); err != nil {
		return err
	}

	pw, err := readPassword(os.Stdin, os.Stderr)
	if err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := setupDB(ctx, *cfgPath)
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	return createAccount(ctx, db.GetConn(), pw, os.Stdout, p)
}

// readPassword: с терминала — двойной ввод без эха, иначе первая строка stdin.
func readPassword(in *os.File, prompt io.Writer) (string, error) {
	if !term.IsTerminal(int(in.Fd())) {
		return readPasswordLine(in)
	}

	read := func(p string) (string, error) {
		fmt.Fprint(prompt, p)

		b, err := term.ReadPassword(int(in.Fd()))

		fmt.Fprintln(prompt)

		return string(b), err
	}

	pw, err := read("Password: ")
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}

	again, err := read("Repeat password: ")
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}

	if pw != again {
		return "", errors.New("passwords do not match")
	}

	return pw, nil
}

// readPasswordLine читает первую строку, убирая только завершающий \n или \r\n.
func readPasswordLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}

	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

// accountParams содержит параметры новой учётной записи.
type accountParams struct {
	// Login содержит логин учётной записи.
	Login string
	// Role содержит роль учётной записи.
	Role string
	// Name содержит отображаемое имя пользователя.
	Name string
	// Email содержит адрес электронной почты учётной записи.
	Email string
}

// validate нормализует логин на месте и проверяет логин и роль.
func (p *accountParams) validate() error {
	p.Login = auth.NormalizeLogin(p.Login)
	if !auth.ValidLogin(p.Login) {
		return errors.New(
			"invalid login: 3-64 chars of a-z, 0-9, '.', '_', '-'",
		)
	}

	switch p.Role {
	case "admin", "editor", "viewer":
		return nil
	default:
		return fmt.Errorf(
			"invalid role %q: want admin, editor or viewer",
			p.Role,
		)
	}
}

// createAccount проверяет параметры и создаёт учётную запись в транзакции.
func createAccount(
	ctx context.Context,
	pool txPool,
	pw string,
	out io.Writer,
	p accountParams,
) error {
	if err := p.validate(); err != nil {
		return err
	}

	login := p.Login

	if err := auth.ValidatePassword(pw); err != nil {
		return fmt.Errorf("%w (password must be 12-128 characters)", err)
	}

	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	actor := "ctl"
	if u, uerr := user.Current(); uerr == nil {
		actor = u.Username
	}

	ctx = audit.WithActor(ctx, audit.Actor{
		Login: actor, Method: audit.MethodCtl, OpID: uuid.New().String(),
	})

	view := accountView{
		Login:              login,
		Role:               p.Role,
		Source:             "local",
		MustChangePassword: true,
	}

	err = store.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		if _, cerr := q.CreateAccount(ctx, sqlcgen.CreateAccountParams{
			ID:                 pgtype.UUID{Bytes: uuid.New(), Valid: true},
			Login:              login,
			DisplayName:        p.Name,
			Email:              p.Email,
			Source:             view.Source,
			Role:               p.Role,
			PasswordHash:       &hash,
			Permissions:        []string{},
			MustChangePassword: true,
		}); cerr != nil {
			return cerr
		}

		details, derr := audit.Diff(
			nil,
			view,
			"login",
			"role",
			"source",
			"must_change_password",
		)
		if derr != nil {
			return derr
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "account.create", ObjectType: "account", ObjectKey: login,
			Result: audit.ResultSuccess, Details: details,
		})
	})

	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("account %q already exists", login)
	}

	if err != nil {
		return err
	}

	fmt.Fprintf(
		out,
		"account %s created, password change required at first login\n",
		login,
	)

	return nil
}
