package handlers

import (
	"math"
	"testing"

	"prism/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRevisionCallbackFitsTelegramLimit(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	for _, action := range []string{"cron_set", "chat_del"} {
		data := revisionCallback(action, id, math.MaxInt64)
		gotID, revision, ok := parseRevisionCallback(data)
		require.LessOrEqual(t, len(data), 64)
		require.True(t, ok)
		require.Equal(t, id, gotID)
		require.EqualValues(t, math.MaxInt64, revision)
	}

	_, _, ok := parseRevisionCallback("chat_del;" + id.String())
	require.False(t, ok)
}

func TestCronToggleError(t *testing.T) {
	t.Parallel()

	err := &shareddelivery.ValidationError{Fields: []shareddelivery.FieldError{{
		Path: "/cron", Code: "impossible_date", Message: "внутренняя ошибка",
	}}}
	require.Equal(
		t,
		"Указанной даты нет. Измените день месяца или месяц в кабинете.",
		cronToggleError(err),
	)

	err.Fields[0].Code = "invalid"
	require.Equal(t, "Не удалось изменить расписание.", cronToggleError(err))
}
