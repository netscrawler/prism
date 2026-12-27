package connection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type (
	// Store хранит настройки подключений и шифрует секретные поля.
	Store struct {
		q      *sqlcgen.Queries
		cipher *secret.Cipher
	}

	// Entry содержит настройки, предназначенные для внутреннего использования.
	Entry struct {
		ID             pgtype.UUID
		Name           string
		Kind           Kind
		Revision       int64
		UpdatedAt      pgtype.Timestamptz
		UpdatedBy      Actor
		Config         any    `json:"-"`
		HTTPSecretName string `json:"-"`
	}

	// Actor идентифицирует автора изменения подключения.
	Actor struct {
		ID    pgtype.UUID
		Login string
	}
)

const (
	// Имя подключения не может содержать NUL. Отдельный префикс AAD исключает
	// перенос шифртекста между подключениями и секретами HTTP.
	connectionAAD = "connections\x00"
)

// ErrNoSecretsKey сообщает, что операция требует ключа шифрования.
var ErrNoSecretsKey = errors.New("PRISM_SECRETS_KEY is not set")

// NewStore принимает запросы на пуле либо в уже открытой транзакции.
func NewStore(q *sqlcgen.Queries, cipher *secret.Cipher) *Store {
	return &Store{q: q, cipher: cipher}
}

// Insert валидирует и сохраняет новое подключение.
func (s *Store) Insert(
	ctx context.Context,
	kind Kind,
	name string,
	cfg any,
	actor Actor,
) (pgtype.UUID, error) {
	// Временное подключение требует транзакции Service.Create.
	if ScopeFrom(ctx).DraftID != uuid.Nil {
		return pgtype.UUID{}, ErrInvalidMutation
	}

	if err := s.validate(ctx, kind, name, cfg); err != nil {
		return pgtype.UUID{}, err
	}

	return s.insert(ctx, kind, name, cfg, actor, nil)
}

func (s *Store) insert(
	ctx context.Context,
	kind Kind,
	name string,
	cfg any,
	actor Actor,
	credential *CredentialLink,
) (pgtype.UUID, error) {
	if IsLocal(name) {
		return pgtype.UUID{}, ErrInvalidMutation
	}

	id := scopeID(uuid.New())
	scope := ScopeFrom(ctx)
	displayName := name

	if scope.DraftID != uuid.Nil {
		if !actor.ID.Valid || actor.ID != scopeID(scope.ActorID) {
			return pgtype.UUID{}, ErrNotFound
		}

		name = reportPrefix + uuid.UUID(id.Bytes).String()
	}

	properties, ciphertext, err := s.encodeConfig(kind, name, cfg)
	if err != nil {
		return pgtype.UUID{}, err
	}

	err = s.q.InsertConnection(ctx, sqlcgen.InsertConnectionParams{
		ID:             id,
		Name:           name,
		Kind:           string(kind),
		Properties:     properties,
		Secrets:        ciphertext,
		UpdatedByID:    actor.ID,
		UpdatedByLogin: actor.Login,
		HttpSecretName: credential.secretName(),
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf(
			"insert %s connection %q: %w",
			kind,
			name,
			err,
		)
	}

	if scope.DraftID != uuid.Nil {
		n, err := s.q.CreateDraftConnection(
			ctx,
			sqlcgen.CreateDraftConnectionParams{
				ConnectionID: id,
				DisplayName:  displayName,
				ReportID:     scopeID(scope.ReportID),
				DraftID:      scopeID(scope.DraftID),
				Actor:        actor.ID,
			},
		)
		if err != nil {
			return pgtype.UUID{}, err
		}

		if n == 0 {
			return pgtype.UUID{}, ErrNotFound
		}
	}

	return id, nil
}

func (s *Store) encodeConfig(
	kind Kind,
	name string,
	cfg any,
) (properties, ciphertext []byte, err error) {
	fields := make(map[string]string)

	properties, err = json.Marshal(
		splitConfig(reflect.ValueOf(cfg), "", fields),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("encode connection properties: %w", err)
	}

	ciphertext, err = s.encryptSecrets(kind, name, fields)

	return properties, ciphertext, err
}

// Get читает настройки подключения и регистрирует расшифрованные секреты.
func (s *Store) Get(
	ctx context.Context,
	kind Kind,
	name string,
) (Entry, error) {
	if err := CheckScope(ctx, s.q, name); err != nil {
		return Entry{}, err
	}

	row, err := s.q.GetConnection(ctx, sqlcgen.GetConnectionParams{
		Kind: string(kind),
		Name: name,
	})
	if err != nil {
		return Entry{}, fmt.Errorf("get %s connection %q: %w", kind, name, err)
	}

	return s.decodeEntry(row)
}

func (s *Store) decodeEntry(row sqlcgen.Connection) (Entry, error) {
	cfg, err := s.decodeConfig(
		Kind(row.Kind),
		row.Name,
		row.Properties,
		row.Secrets,
	)
	if err != nil {
		return Entry{}, fmt.Errorf(
			"decode %s connection %q: %w",
			row.Kind,
			row.Name,
			err,
		)
	}

	var name string

	if row.HttpSecretName != nil {
		name = *row.HttpSecretName
	}

	return Entry{
		HTTPSecretName: name,
		ID:             row.ID,
		Name:           row.Name,
		Kind:           Kind(row.Kind),
		Revision:       row.Revision,
		UpdatedAt:      row.UpdatedAt,
		UpdatedBy:      Actor{ID: row.UpdatedByID, Login: row.UpdatedByLogin},
		Config:         cfg,
	}, nil
}

func (s *Store) validate(
	ctx context.Context,
	kind Kind,
	name string,
	cfg any,
) error {
	if !validConnectionName(name) {
		return errors.New("invalid connection name")
	}

	var lookupErr error

	err := kind.Validate(cfg, func(grafana string) bool {
		_, lookupErr = s.q.LockGrafanaForPrometheus(ctx, grafana)

		return lookupErr == nil
	})
	if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
		return fmt.Errorf(
			"look up Grafana for %s connection %q: %w",
			kind,
			name,
			lookupErr,
		)
	}

	if err != nil {
		return fmt.Errorf("validate %s connection %q: %w", kind, name, err)
	}

	return validateStoredProperties(cfg)
}

func validConnectionName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name &&
		utf8.ValidString(name) && utf8.RuneCountInString(name) <= 128 &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

func (s *Store) encryptSecrets(
	kind Kind,
	name string,
	fields map[string]string,
) ([]byte, error) {
	if len(fields) == 0 {
		return nil, nil
	}

	if s.cipher == nil {
		return nil, ErrNoSecretsKey
	}

	data, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("encode connection secrets: %w", err)
	}

	ciphertext, err := s.cipher.Encrypt(
		name,
		connectionAAD+string(kind),
		string(data),
	)
	if err != nil {
		return nil, err
	}

	return []byte(ciphertext), nil
}

func (s *Store) decodeConfig(
	kind Kind,
	name string,
	properties, ciphertext []byte,
) (any, error) {
	configType := kind.ConfigType()
	if configType == nil {
		return nil, fmt.Errorf("unknown connection kind %q", kind)
	}

	fields, err := s.decryptSecrets(kind, name, ciphertext)
	if err != nil {
		return nil, err
	}

	cfg := reflect.New(configType)
	if err := json.Unmarshal(properties, cfg.Interface()); err != nil {
		return nil, fmt.Errorf("decode connection properties: %w", err)
	}

	restoreSecrets(cfg.Elem(), "", fields, true)

	if len(fields) > 0 {
		return nil, errors.New("unexpected encrypted connection fields")
	}

	settings := cfg.Elem().Interface()
	if err := validateStoredProperties(settings); err != nil {
		return nil, err
	}

	if pg, ok := settings.(PostgresConfig); ok {
		secret.RegisterDSN(pg.DSN)
	}

	return settings, nil
}

func (s *Store) decryptSecrets(
	kind Kind,
	name string,
	ciphertext []byte,
) (map[string]string, error) {
	if ciphertext == nil {
		return nil, nil //nolint:nilnil // NULL означает отсутствие секретов.
	}

	if s.cipher == nil {
		return nil, ErrNoSecretsKey
	}

	data, err := s.cipher.Decrypt(
		name,
		connectionAAD+string(kind),
		string(ciphertext),
	)
	if err != nil {
		return nil, err
	}

	var fields map[string]string

	if err := json.Unmarshal([]byte(data), &fields); err != nil {
		return nil, fmt.Errorf("decode connection secrets: %w", err)
	}

	return fields, nil
}
