package intent

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

// BotBindings остаются в памяти процесса, в снимок попадают только метки.
type BotBindings struct {
	Telegram, Max secret.String
}

// Destinations связывает принятые назначения с действующими ботами исполнителя.
type Destinations struct {
	Stamps map[int32]string
	Bots   BotBindings
}

type address struct {
	ID      int32                `json:"ID"`
	Channel models.RecipientType `json:"Channel"`
	Path    *string              `json:"Path"`
	Chat    *int64               `json:"Chat"`
	Topic   *int                 `json:"Topic"`
	To      []string             `json:"To"`
	Copy    []string             `json:"Copy"`
}

func recipientAddress(id int32, r models.Recipient) address {
	a := address{ID: id, Channel: r.Type, Path: r.RemotePath, Topic: r.ThreadID}
	if r.Chat != nil {
		a.Chat = &r.Chat.ChatID
	}

	if r.Email != nil {
		a.To, a.Copy = r.Email.Dest, r.Email.Copy
	}

	return a
}

func (b BotBindings) stamp(key []byte, a address) (string, error) {
	mac := hmac.New(sha256.New, key)
	if err := json.NewEncoder(mac).Encode(a); err != nil {
		return "", err
	}

	var token secret.String

	switch a.Channel {
	case models.TelegramRecipient:
		token = b.Telegram
	case models.MaxRecipient:
		token = b.Max
	}

	if _, err := mac.Write([]byte(token.Value())); err != nil {
		return "", err
	}

	return hex.EncodeToString(mac.Sum(nil)), nil
}

// Stamp фиксирует адрес без шаблона, статуса участия и разрешения рассылки.
func (b BotBindings) Stamp(
	key []byte,
	id int32,
	r models.Recipient,
) (string, error) {
	return b.stamp(key, recipientAddress(id, r))
}

// Version использует стабильную сортировку ключей JSON, включая пустой объект.
func Version(key []byte, stamps map[int32]string) (string, error) {
	mac := hmac.New(sha256.New, key)
	if err := json.NewEncoder(mac).Encode(stamps); err != nil {
		return "", err
	}

	return hex.EncodeToString(mac.Sum(nil)), nil
}

var errChanged = errors.New("delivery destination changed")

func (d *Destinations) check(
	ctx context.Context,
	q *sqlcgen.Queries,
	id *int32,
	r models.Recipient,
) error {
	if id == nil || d.Stamps[*id] == "" {
		return errChanged
	}

	row, err := q.DeliveryDestination(ctx, *id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errChanged
	}

	if err != nil {
		return err
	}

	if row.Type == nil {
		return errChanged
	}

	live := address{
		ID:      *id,
		Channel: models.RecipientType(*row.Type),
		Path:    row.RemotePath,
		Chat:    row.ChatID,
		To:      row.Dest,
		Copy:    row.Copy,
	}
	if row.ThreadID != nil {
		live.Topic = new(int(*row.ThreadID))
	}

	current, err := d.Bots.stamp(row.Secret, live)
	if err != nil {
		return err
	}

	actual, err := d.Bots.Stamp(row.Secret, *id, r)
	if err != nil {
		return err
	}

	if current != d.Stamps[*id] || actual != current {
		return errChanged
	}

	return nil
}
