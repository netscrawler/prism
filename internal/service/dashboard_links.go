package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrDashboardPassword требует пароль от ссылки без входа в кабинет.
	ErrDashboardPassword = errors.New("dashboard link password required")
	frameOrigin          = regexp.MustCompile(
		`^https://[a-zA-Z0-9.-]+(:\d+)?$`,
	)
	// Одна проверка Argon2id занимает 64 МиБ, в том числе у анонимного зрителя.
	dashboardPasswordSlots = make(chan struct{}, 2)
)

// DashboardLinkCreate отделяет пароль и срок от сохраняемой политики.
type DashboardLinkCreate struct {
	DashboardLinkInput

	Password  *string    `json:"password,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// DashboardLinkInput ограничивает доступ к конкретной публикации.
type DashboardLinkInput struct {
	Version        int64                      `json:"version"`
	Tabs           []string                   `json:"tabs,omitempty"`
	Panels         []string                   `json:"panels,omitempty"`
	FixedParams    map[string]json.RawMessage `json:"fixed_params,omitempty"`
	AllowExport    bool                       `json:"allow_export"`
	AllowDrilldown bool                       `json:"allow_drilldown"`
	FrameAncestors []string                   `json:"frame_ancestors,omitempty"`
}

// DashboardLinkItem содержит только открытые издателю метаданные.
type DashboardLinkItem struct {
	ID        uuid.UUID  `json:"id"`
	Version   int64      `json:"version"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Protected bool       `json:"protected"`
}

func invalidLinkVersion() error {
	return &auth.ValidationError{
		Field:   "version",
		Code:    "invalid_link",
		Message: "Обновите публикацию перед выпуском ссылки.",
	}
}

func (in DashboardLinkCreate) validate(version int64) error {
	invalid := func(field, msg string) error {
		return &auth.ValidationError{
			Field:   field,
			Code:    "invalid_link",
			Message: msg,
		}
	}
	switch {
	case in.Version != version:
		return invalidLinkVersion()
	case in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()):
		return invalid("expires_at", "Укажите срок в будущем.")
	case in.Password != nil && auth.ValidatePassword(*in.Password) != nil:
		return invalid(
			"password",
			"Укажите пароль длиной от 12 до 128 символов.",
		)
	}

	for _, origin := range in.FrameAncestors {
		_, err := store.NormalizeSecretHost(
			strings.TrimPrefix(origin, "https://"),
		)
		if !frameOrigin.MatchString(origin) || err != nil {
			return invalid(
				"frame_ancestors",
				"Укажите точные HTTPS-адреса сайтов без пути.",
			)
		}
	}

	return nil
}

func lockLinkPublisher(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) error {
	if _, err := q.LockDashboard(ctx, accessUUID(id)); err != nil {
		return queryError(err)
	}

	row, err := readDashboard(ctx, q, id, false)
	if err == nil && !canWriteDashboard(row.Level, dashboardPublishAction) {
		return auth.ErrPermissionDenied
	}

	return err
}

// CreateLink возвращает токен один раз при выпуске ссылки.
func (m *DashboardManager) CreateLink(
	ctx context.Context,
	id uuid.UUID,
	in DashboardLinkCreate,
) (string, error) {
	// Варианты могут зависеть от источников. Не держим блокировку дашборда во время расчёта.
	var options map[string][]string

	if len(in.FixedParams) > 0 {
		if err := m.CheckWrite(ctx, id, dashboardPublishAction); err != nil {
			return "", err
		}

		result, err := m.ExecuteFiltered(
			ctx,
			id,
			DashboardQuery{
				Panels:      []string{},
				OptionsOnly: true,
				Values:      in.FixedParams,
			},
		)
		if _, conflict := errors.AsType[*models.VersionConflictError](
			err,
		); conflict {
			return "", invalidLinkVersion()
		}

		if err != nil {
			return "", err
		}

		if result.Version != in.Version {
			return "", invalidLinkVersion()
		}

		options = result.Options
	}

	var secret [32]byte

	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}

	token := base64.RawURLEncoding.EncodeToString(secret[:])

	err := m.write(
		ctx,
		id,
		"dashboard.link.create",
		func(q *sqlcgen.Queries) error {
			if err := lockLinkPublisher(ctx, q, id); err != nil {
				return err
			}

			doc, publication, err := publishedDashboard(ctx, q, id)
			if err != nil {
				return err
			}

			if validationErr := in.validate(
				publication.Version,
			); validationErr != nil {
				return validationErr
			}

			if validationErr := validateDashboardLink(
				doc,
				in.DashboardLinkInput,
				options,
			); validationErr != nil {
				return validationErr
			}

			row := sqlcgen.CreateDashboardLinkParams{
				ID:          accessUUID(uuid.New()),
				DashboardID: accessUUID(id),
				Version:     publication.Version,
				TokenHash:   auth.HashToken(token),
			}
			if in.Password != nil {
				hash, hashErr := auth.HashPassword(*in.Password)
				if hashErr != nil {
					return hashErr
				}

				row.PasswordHash = &hash
			}

			if in.ExpiresAt != nil {
				row.ExpiresAt = pgtype.Timestamptz{
					Time:  *in.ExpiresAt,
					Valid: true,
				}
			}

			row.Policy, err = json.Marshal(in.DashboardLinkInput)
			if err != nil {
				return err
			}

			return q.CreateDashboardLink(ctx, row)
		},
	)
	if err != nil {
		return "", err
	}

	return token, nil
}

// Links перечисляет действующие ссылки текущей публикации.
func (m *DashboardManager) Links(
	ctx context.Context,
	id uuid.UUID,
) ([]DashboardLinkItem, error) {
	row, err := m.q.ListDashboardLinks(
		ctx,
		sqlcgen.ListDashboardLinksParams{
			DashboardID: accessUUID(id),
			Actor:       accessActor(ctx),
		},
	)
	if err != nil {
		return nil, queryError(err)
	}

	if !canWriteDashboard(row.Level, dashboardPublishAction) {
		return nil, m.AuditDenied(ctx, "dashboard.links")
	}

	var items []DashboardLinkItem

	if err := json.Unmarshal(row.Items, &items); err != nil {
		return nil, err
	}

	return items, nil
}

// RevokeLink удаляет только ссылку указанного дашборда.
func (m *DashboardManager) RevokeLink(
	ctx context.Context,
	id, linkID uuid.UUID,
) error {
	return m.write(
		ctx,
		id,
		"dashboard.link.revoke",
		func(q *sqlcgen.Queries) error {
			if err := lockLinkPublisher(ctx, q, id); err != nil {
				return err
			}

			count, err := q.RevokeDashboardLink(
				ctx,
				sqlcgen.RevokeDashboardLinkParams{
					ID:          accessUUID(linkID),
					DashboardID: accessUUID(id),
				},
			)
			if err == nil && count == 0 {
				return models.ErrNotFound
			}

			return err
		},
	)
}

type dashboardLink struct {
	DashboardLinkInput

	ID     uuid.UUID
	linkID pgtype.UUID
}

func (l *dashboardLink) check(ctx context.Context, q *sqlcgen.Queries) error {
	_, err := q.CheckDashboardLink(ctx, l.linkID)

	return queryError(err)
}

func (m *DashboardManager) readLink(
	ctx context.Context,
	token string,
) (*dashboardLink, *string, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return nil, nil, models.ErrNotFound
	}

	row, err := m.q.OpenDashboardLink(ctx, auth.HashToken(token))
	if err != nil {
		return nil, nil, queryError(err)
	}

	link := &dashboardLink{ID: row.DashboardID.Bytes, linkID: row.ID}
	if err := json.Unmarshal(row.Policy, &link.DashboardLinkInput); err != nil {
		return nil, nil, err
	}

	link.Version = row.Version

	return link, row.PasswordHash, nil
}

// LinkFrames открывает только список источников для CSP страницы входа.
func (m *DashboardManager) LinkFrames(
	ctx context.Context,
	token string,
) ([]string, error) {
	link, _, err := m.readLink(ctx, token)
	if err != nil {
		return nil, err
	}

	return link.FrameAncestors, nil
}

func (m *DashboardManager) openLink(
	ctx context.Context,
	token, password string,
) (*dashboardLink, error) {
	link, hash, err := m.readLink(ctx, token)
	if err != nil {
		return nil, err
	}

	if hash != nil {
		if err := checkDashboardPassword(ctx, *hash, password); err != nil {
			return nil, err
		}
	}

	return link, nil
}

func checkDashboardPassword(ctx context.Context, hash, password string) error {
	if auth.ValidatePassword(password) != nil {
		return ErrDashboardPassword
	}

	select {
	case dashboardPasswordSlots <- struct{}{}:
		defer func() { <-dashboardPasswordSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}

	if !auth.CheckPassword(hash, password) {
		return ErrDashboardPassword
	}

	return nil
}
