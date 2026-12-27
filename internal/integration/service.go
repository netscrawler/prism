package integration

import (
	"context"
	"errors"
	"time"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Service сохраняет настройки отдельно от работающих клиентов.
type Service struct {
	pool   *pgxpool.Pool
	cipher *secret.Cipher
	probe  func(context.Context, Settings, secret.String) error
}

// New связывает настройки с хранилищем и ключом процесса.
func New(pool *pgxpool.Pool, cipher *secret.Cipher) *Service {
	return &Service{pool: pool, cipher: cipher, probe: probe}
}

// State показывает последнюю активную и ожидающую версии. При ошибке канал не работает.
type State struct {
	Checked   *Settings `json:"-"`
	Revision  int64     `json:"revision"`
	Active    *Settings `json:"active"`
	Pending   *Settings `json:"pending"`
	ErrorCode string    `json:"error_code,omitempty"`
}

type record struct {
	revision int64
	active   version
	pending  *version
	code     string
}

func (r record) state() State {
	state := State{
		Revision:  r.revision,
		Active:    &r.active.Settings,
		ErrorCode: r.code,
	}
	if r.pending != nil {
		state.Pending = &r.pending.Settings
	}

	return state
}

func (r record) latest() version {
	if r.pending != nil {
		return *r.pending
	}

	return r.active
}

func load(ctx context.Context, q sqlcgen.DBTX, channel string) (record, error) {
	if channel != channelSMTP && channel != channelSMB &&
		channel != channelTelegram &&
		channel != channelMax {
		return record{}, ErrChannel
	}

	var r record

	err := q.QueryRow(ctx, `select revision,active,pending,error_code
		from integration_settings where channel=$1`, channel).Scan(&r.revision, &r.active, &r.pending, &r.code)

	return r, err
}

// Get возвращает безопасные сведения о канале.
func (s *Service) Get(ctx context.Context, channel string) (State, error) {
	r, err := load(ctx, s.pool, channel)
	if err != nil {
		return State{}, err
	}

	return r.state(), nil
}

func (s *Service) prepare(
	ctx context.Context,
	channel string,
	r record,
	in Input,
) (version, error) {
	cfg, err := in.settings(channel)
	if err != nil || !cfg.Enabled {
		return version{}, err
	}

	pass := secret.String(in.Password)
	if pass == "" {
		base := r.latest()
		if base.Settings != cfg {
			return version{}, ErrPasswordRequired
		}

		pass, err = s.decrypt(channel, base)
		if err != nil {
			return version{}, err
		}
	}

	v, err := s.encrypt(channel, cfg, pass.Value())
	if err != nil {
		return version{}, err
	}

	if s.probe(ctx, cfg, pass) != nil {
		return version{}, ErrCheck
	}

	return v, nil
}

// Check проверяет ввод без изменения настроек.
func (s *Service) Check(
	ctx context.Context,
	channel string,
	revision int64,
	in Input,
) (State, error) {
	return s.apply(ctx, channel, revision, in, false)
}

// Save повторяет пробу до записи независимо от результата Check на клиенте.
func (s *Service) Save(
	ctx context.Context,
	channel string,
	revision int64,
	in Input,
) (State, error) {
	return s.apply(ctx, channel, revision, in, true)
}

func (s *Service) apply(
	ctx context.Context,
	channel string,
	revision int64,
	in Input,
	save bool,
) (State, error) {
	r, err := load(ctx, s.pool, channel)
	if err != nil {
		return State{}, err
	}

	if _, ok := audit.ActorFrom(ctx); !ok {
		return State{}, errors.New("integration: missing audit actor")
	}

	event := audit.Event{
		Action:     "integration.check",
		ObjectType: "integration",
		ObjectKey:  channel,
		Result:     audit.ResultSuccess,
	}
	if save {
		event.Action = "integration.update"
	}

	var v version

	switch {
	case r.revision != revision:
		err = ErrConflict
	case channel == channelTelegram || channel == channelMax:
		v, err = s.prepareBot(ctx, channel, r.latest(), in, save)
	default:
		v, err = s.prepare(ctx, channel, r, in)
	}

	if err == nil && save {
		event.Details = map[string]any{
			"revision": map[string]int64{"old": revision, "new": revision + 1},
			"enabled": map[string]bool{
				"old": r.latest().Enabled,
				"new": v.Enabled,
			},
		}

		err = s.store(ctx, event, revision, v)
		if err == nil {
			r.pending = &v
			r.revision++

			return r.state(), nil
		}

		if !errors.Is(err, ErrConflict) {
			return State{}, err
		}

		latest, readErr := load(ctx, s.pool, channel)
		if readErr != nil {
			return State{}, readErr
		}

		r = latest
	}

	if errors.Is(err, ErrConflict) {
		event.Result = audit.ResultConflict
	} else if err != nil {
		event.Result = audit.ResultFailed
	}

	auditCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		5*time.Second,
	)

	defer cancel()

	if auditErr := audit.Write(
		auditCtx,
		sqlcgen.New(s.pool),
		event,
	); auditErr != nil {
		return State{}, auditErr
	}

	state := r.state()
	if err == nil && v.HasToken {
		state.Checked = &v.Settings
	}

	return state, err
}

func (s *Service) store(
	ctx context.Context,
	event audit.Event,
	revision int64,
	v version,
) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, updateErr := tx.Exec(
			ctx,
			`update integration_settings set pending=$3, revision=revision+1
			where channel=$1 and revision=$2`,
			event.ObjectKey,
			revision,
			v,
		)
		if updateErr != nil {
			return updateErr
		}

		if tag.RowsAffected() == 0 {
			return ErrConflict
		}

		return audit.Write(ctx, sqlcgen.New(tx), event)
	})
}
