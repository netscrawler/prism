package postgres

import (
	"testing"

	"prism/internal/connection"

	"github.com/stretchr/testify/require"
)

func TestCompletionCursor(t *testing.T) {
	entry := connection.Entry{Kind: connection.Postgres, Config: Config{}}
	got, err := Complete(t.Context(), entry, "/*я💡*/ seLxx 1", 11)
	require.NoError(t, err)
	require.Equal(
		t,
		Completion{
			From:  8,
			To:    13,
			Items: []CompletionItem{{Label: "SELECT", Insert: "SELECT"}},
		},
		got,
	)

	for _, word := range []string{"SELECT", "FROM", "WHERE"} {
		got, err = Complete(t.Context(), entry, word, len(word))
		require.NoError(t, err)
		require.Equal(
			t,
			Completion{
				From:  len(word),
				To:    len(word),
				Items: []CompletionItem{},
			},
			got,
		)
	}

	for _, cursor := range []int{-1, 1, 3} {
		_, err = Complete(t.Context(), entry, "💡", cursor)
		require.ErrorIs(t, err, ErrCursor)
	}
}

func TestCompletionContext(t *testing.T) {
	for _, tc := range []struct {
		sql  string
		want completionContext
	}{
		{"SELECT * FROM ", completionContext{relations: true}},
		{"SELECT * FROM /* note */ Sales.or", completionContext{relations: true, schema: "sales", prefix: "or"}},
		{"SELECT * FROM sales.orders AS o WHERE o.", completionContext{schema: "sales", table: "orders"}},
		{"SELECT * FROM sales.orders o JOIN inventory i ON i.", completionContext{table: "inventory"}},
		{`SELECT * FROM "My"."A""B" AS "O" WHERE "O".`, completionContext{schema: "My", table: `A"B`}},
		{"SELECT * FROM a o; SELECT * FROM b o WHERE o.", completionContext{table: "b"}},
		{"SELECT * FROM a o JOIN b o ON o.", completionContext{}},
		{"SELECT * FROM a o WHERE a.", completionContext{}},
		{"SELECT * FROM a WHERE a.", completionContext{table: "a"}},
		{"SELECT * FROM a WHERE EXISTS (SELECT 1 FROM b o) AND o.", completionContext{}},
		{`SELECT * FROM sales."Ord`, completionContext{relations: true, schema: "sales", prefix: "Ord"}},
		{"SELECT * FROM a o WHERE EXISTS (SELECT 1 FROM b o) AND o.", completionContext{}},
		{"SELECT '-- FROM false o' FROM t o WHERE o.", completionContext{table: "t"}},
		{"SELECT * FROM a o WHERE x='o.", completionContext{}},
		{"SELECT * FROM a o -- o.", completionContext{}},
		{"SELECT * FROM a o /* o.", completionContext{}},
	} {
		got, _, _ := scanCompletion(tc.sql, len(tc.sql))
		require.Equal(t, tc.want, got, tc.sql)
	}
}
