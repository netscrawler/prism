package orchestrator

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/models"

	"github.com/stretchr/testify/require"
)

// stubMsgDeleter фиксирует вызов удаления сообщения и возвращает заданную ошибку.
type stubMsgDeleter struct {
	// err задаёт ошибку удаления сообщения.
	err error
	// called считает обращения к тестовому адаптеру.
	called bool
}

// DeleteMsg фиксирует вызов удаления сообщения и возвращает заданную ошибку.
func (s *stubMsgDeleter) DeleteMsg(context.Context, models.SentMessage) error {
	s.called = true

	return s.err
}

// TestDeleter_DeleteOne проверяет выбор адаптера доставки по ChType/полям
// сообщения, отметку удаления и признак окончательной ошибки.
func TestDeleter_DeleteOne(t *testing.T) {
	tests := []struct {
		// name называет тестовый сценарий.
		name string
		// msg содержит сообщение тестового сценария.
		msg models.SentMessage
		// tgErr задаёт ошибку удаления через Telegram.
		tgErr error
		// maxErr задаёт ошибку удаления через Max.
		maxErr error
		// wantMarkDeleted указывает, должна ли запись получить отметку удаления.
		wantMarkDeleted bool
		// wantTerminalFailure указывает, исчерпаны ли попытки очистки.
		wantTerminalFailure bool
		// wantTgCalled указывает, ожидается ли вызов Telegram.
		wantTgCalled bool
		// wantMaxCalled указывает, ожидается ли вызов Max.
		wantMaxCalled bool
	}{
		{
			name:            "успешная отправка через tg помечает сообщение удалённым",
			msg:             models.SentMessage{ChType: models.ChatTypeTg},
			wantMarkDeleted: true,
			wantTgCalled:    true,
		},
		{
			name:            "успешная отправка через max помечает сообщение удалённым",
			msg:             models.SentMessage{ChType: models.ChatTypeMax},
			wantMarkDeleted: true,
			wantMaxCalled:   true,
		},
		{
			name:            "неизвестный ChType с ненулевым MessageID маршрутизируется в tg",
			msg:             models.SentMessage{ChType: "", MessageID: 1},
			wantMarkDeleted: true,
			wantTgCalled:    true,
		},
		{
			name: "неизвестный ChType с MessageIDStr маршрутизируется в max, даже если задан и MessageID",
			msg: models.SentMessage{
				ChType:       "",
				MessageID:    1,
				MessageIDStr: new("mid"),
			},
			wantMarkDeleted: true,
			wantMaxCalled:   true,
		},
		{
			name: "неизвестный ChType без MessageID и MessageIDStr помечает удалённым без вызова адаптеров",
			msg: models.SentMessage{
				ChType:       "",
				MessageID:    0,
				MessageIDStr: nil,
			},
			wantMarkDeleted:     true,
			wantTerminalFailure: true,
		},
		{
			name: "свежая ошибка удаления не помечает сообщение удалённым",
			msg: models.SentMessage{
				ChType: models.ChatTypeTg,
				Time:   time.Now(),
			},
			tgErr:           errors.New("telegram unavailable"),
			wantMarkDeleted: false,
			wantTgCalled:    true,
		},
		{
			name: "ошибка удаления старше 48 часов всё равно помечает сообщение удалённым",
			msg: models.SentMessage{
				ChType: models.ChatTypeTg,
				Time:   time.Now().Add(-49 * time.Hour),
			},
			tgErr:               errors.New("telegram unavailable"),
			wantMarkDeleted:     true,
			wantTerminalFailure: true,
			wantTgCalled:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tg := &stubMsgDeleter{err: tt.tgErr}
			mx := &stubMsgDeleter{err: tt.maxErr}
			d := &Deleter{
				tgDel:  tg,
				maxDel: mx,
				log:    slog.New(slog.DiscardHandler),
			}

			marked, terminal := d.deleteOne(t.Context(), tt.msg)

			require.Equal(t, tt.wantMarkDeleted, marked)
			require.Equal(t, tt.wantTerminalFailure, terminal)

			if tg.called != tt.wantTgCalled {
				t.Errorf(
					"tgDel.called = %v, want %v",
					tg.called,
					tt.wantTgCalled,
				)
			}

			if mx.called != tt.wantMaxCalled {
				t.Errorf(
					"maxDel.called = %v, want %v",
					mx.called,
					tt.wantMaxCalled,
				)
			}
		})
	}
}

type cleanupFixture struct {
	messages     []models.SentMessage
	marks        []bool
	commitErr    error
	committed    bool
	alerts       []string
	alertedEarly bool
}

func (*cleanupFixture) MarkEndOfDayMsgDeleted(
	context.Context,
) error {
	return nil
}

func (*cleanupFixture) RemoveDeletedMessages(context.Context) (int64, error) {
	return 0, nil
}

func (f *cleanupFixture) WithLockedMsgsToDelete(
	ctx context.Context,
	deleteOne func(context.Context, models.SentMessage) bool,
) error {
	for _, msg := range f.messages {
		f.marks = append(f.marks, deleteOne(ctx, msg))
	}

	f.committed = f.commitErr == nil

	return f.commitErr
}

func (f *cleanupFixture) Alert(_ context.Context, text string) error {
	f.alertedEarly = f.alertedEarly || !f.committed
	f.alerts = append(f.alerts, text)

	return nil
}

func TestDeleterAlertsAfterCommitOnlyForTerminalFailures(t *testing.T) {
	now := time.Now()
	success := models.SentMessage{ChType: models.ChatTypeMax, Time: now}
	retry := models.SentMessage{ChType: models.ChatTypeTg, Time: now}
	expired := models.SentMessage{
		ChType: models.ChatTypeTg,
		Time:   now.Add(-49 * time.Hour),
	}
	missing := models.SentMessage{Time: now, Title: "private title"}

	for _, tc := range []struct {
		name      string
		messages  []models.SentMessage
		commitErr error
		wantMarks []bool
		wantAlert bool
	}{
		{
			name:      "успех и временная ошибка",
			messages:  []models.SentMessage{success, retry},
			wantMarks: []bool{true, false},
		},
		{
			name:      "две окончательные ошибки",
			messages:  []models.SentMessage{success, retry, expired, missing},
			wantMarks: []bool{true, false, true, true},
			wantAlert: true,
		},
		{
			name:      "откат отметок",
			messages:  []models.SentMessage{expired, missing},
			commitErr: errors.New("commit failed"),
			wantMarks: []bool{true, true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &cleanupFixture{
				messages:  tc.messages,
				commitErr: tc.commitErr,
			}
			tg := &stubMsgDeleter{err: errors.New("private transport error")}
			deleter := NewDeleter(
				nil,
				tg,
				&stubMsgDeleter{},
				fixture,
				fixture,
				slog.New(slog.DiscardHandler),
			)

			deleter.delete(t.Context())
			require.Equal(t, tc.wantMarks, fixture.marks)
			require.False(t, fixture.alertedEarly)

			if tc.wantAlert {
				require.Equal(t, []string{
					"⚠️ Окончательная ошибка очистки сообщений. Не удалено: 2.",
				}, fixture.alerts)
			} else {
				require.Empty(t, fixture.alerts)
			}
		})
	}
}
