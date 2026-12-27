package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/mail"
	"strings"
	"unicode"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// PersonalDelivery содержит версии доступных личных назначений для Me.
type PersonalDelivery struct {
	Email    *string `json:"email"`
	Telegram *string `json:"telegram"`
}

// PersonalRecipient связывает проверенные реквизиты с их версиями.
type PersonalRecipient struct {
	Address  string
	ChatID   *int64
	Versions PersonalDelivery
}

// ValidMailbox разрешает только один адрес без имени, комментариев и управляющих символов.
func ValidMailbox(address string) bool {
	mailbox, err := mail.ParseAddress(address)

	return err == nil && mailbox.Address == address &&
		strings.IndexFunc(address, unicode.IsControl) < 0
}

// ReadPersonalRecipient сверяет учётку с применёнными каналами доставки.
func ReadPersonalRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) (PersonalRecipient, error) {
	account, err := q.PersonalRecipient(ctx, id)
	if err != nil {
		return PersonalRecipient{}, err
	}

	return ResolvePersonalRecipient(
		ctx,
		q,
		uuid.UUID(id.Bytes),
		account.Email,
		account.TelegramID,
	)
}

// ResolvePersonalRecipient рассчитывает версии для уже прочитанной учётки.
func ResolvePersonalRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	email string,
	chatID *int64,
) (PersonalRecipient, error) {
	channels, err := q.ActiveDeliveryBots(ctx)
	if err != nil {
		return PersonalRecipient{}, err
	}

	recipient := PersonalRecipient{ChatID: chatID}
	if ValidMailbox(email) {
		recipient.Address = email
	}

	if (recipient.Address == "" || !channels.Smtp) &&
		(recipient.ChatID == nil || channels.Telegram == "") {
		return recipient, nil
	}

	key, err := db.DeliveryVersionKey(ctx, q)
	if err != nil {
		return PersonalRecipient{}, err
	}

	version := func(channel, address string) *string {
		mac := hmac.New(sha256.New, key)
		fmt.Fprintf(mac, "personal:%s:%s:%s", id, channel, address)

		return new(hex.EncodeToString(mac.Sum(nil)))
	}
	if recipient.Address != "" && channels.Smtp {
		recipient.Versions.Email = version("email", recipient.Address)
	}

	if recipient.ChatID != nil && channels.Telegram != "" {
		recipient.Versions.Telegram = version(
			"telegram",
			fmt.Sprintf("%d:%s", *recipient.ChatID, channels.Telegram),
		)
	}

	return recipient, nil
}
