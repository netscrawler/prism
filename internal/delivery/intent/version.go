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

	"github.com/jackc/pgx/v5"
)

// BotBindings учитывает ID действующих ботов при подтверждении состава получателей.
// У уже принятой отправки фиксируется только адрес.
type BotBindings struct {
	Telegram, Max string
}

// Destinations хранит метки принятых назначений.
type Destinations struct {
	Stamps map[int32]string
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

	var botID string

	switch a.Channel {
	case models.TelegramRecipient:
		botID = b.Telegram
	case models.MaxRecipient:
		botID = b.Max
	}

	if _, err := mac.Write([]byte(botID)); err != nil {
		return "", err
	}

	stamp := hex.EncodeToString(mac.Sum(nil))
	if a.Channel == models.TelegramRecipient ||
		a.Channel == models.MaxRecipient {
		return "chat:" + stamp, nil
	}

	return stamp, nil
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

	bots := BotBindings{}

	current, err := bots.stamp(row.Secret, live)
	if err != nil {
		return err
	}

	actual, err := bots.Stamp(row.Secret, *id, r)
	if err != nil {
		return err
	}

	if actual != current {
		return errChanged
	}

	// До 037 метка включала старый токен. Для этих чатов сверяем адрес снимка с живым.
	saved := d.Stamps[*id]
	if (r.Type == models.TelegramRecipient || r.Type == models.MaxRecipient) &&
		len(saved) == sha256.Size*2 {
		if _, err := hex.DecodeString(saved); err == nil {
			return nil
		}
	}

	if current != saved {
		return errChanged
	}

	return nil
}
