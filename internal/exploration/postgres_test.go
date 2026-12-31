package exploration

import (
	"testing"

	"prism/internal/connection"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestTableRequest(t *testing.T) {
	t.Parallel()

	req := TableRequest{
		Kind: connection.Postgres, Connection: "analytics",
		Schema: `a".b`, Table: `sales"@arg; DELETE FROM sales; --`,
	}
	require.True(t, req.Valid())

	// Коллектор пропускает даже запрос без параметров через pgx.NamedArgs.
	query, args, err := (pgx.NamedArgs{}).RewriteQuery(
		t.Context(),
		nil,
		req.query(2),
		nil,
	)
	require.NoError(t, err)
	require.Empty(t, args)
	require.Equal(
		t,
		`SELECT * FROM "a"".b"."sales""@arg; DELETE FROM sales; --" LIMIT 2`,
		query,
	)

	req.Connection = "@report:private"
	_, _, _, err = (SQLRequest{TableRequest: req}).read(
		t.Context(),
		uuid.New(),
		nil,
		nil,
		2,
	)
	require.ErrorIs(t, err, connection.ErrNotFound)

	req.Table = "sales\x00"
	require.False(t, req.Valid())
}
