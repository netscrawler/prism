package duck

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"
)

// JoinRule задаёт вид соединения и пары полей, равенство которых требуется одновременно.
type JoinRule struct {
	JoinType string    `json:"join_type"`
	Keys     []JoinKey `json:"keys"`
}

// JoinKey связывает поле левой таблицы с полем правой.
type JoinKey struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

var (
	errJoin   = errors.New("duckdb: invalid join")
	joinKinds = map[string]string{
		"inner": "INNER", "left": "LEFT", "right": "RIGHT", "full": "FULL",
		"semi": "SEMI", "anti": "ANTI",
	}
)

// Join соединяет строки в порядке входов, оставляя строки только справа в конце.
func (s *Session) Join(
	ctx context.Context,
	name, leftSource, rightSource string,
	left, right *table.Table,
	rule JoinRule,
) (*table.Table, error) {
	kind := joinKinds[rule.JoinType]
	if kind == "" || len(rule.Keys) == 0 {
		return nil, errJoin
	}

	leftRelation := "memory.main." + quoteIdentifier(leftSource)
	rightRelation := "memory.main." + quoteIdentifier(rightSource)
	leftFields, rightFields := joinFields(left), joinFields(right)
	leftKeys := make(map[string]string)
	rightKeys := make(map[string]bool)
	conditions := make([]string, 0, len(rule.Keys))

	for _, key := range rule.Keys {
		a, lok := leftFields[key.Left]
		b, rok := rightFields[key.Right]

		if !lok || !rok || leftKeys[key.Left] != "" || rightKeys[key.Right] {
			return nil, errJoin
		}

		lt, err := s.comparableType(ctx, leftRelation, left, a)
		if err != nil {
			return nil, err
		}

		rt, err := s.comparableType(ctx, rightRelation, right, b)
		if err != nil {
			return nil, err
		}

		if lt != rt {
			return nil, errJoin
		}

		leftKeys[key.Left] = key.Right
		rightKeys[key.Right] = true
		conditions = append(
			conditions,
			"l."+quoteIdentifier(key.Left)+" = r."+quoteIdentifier(key.Right),
		)
	}

	l, lp := indexedRows(leftRelation, left)
	r, rp := indexedRows(rightRelation, right)
	from := " FROM " + l + " l " + kind + " JOIN " + r + " r ON " +
		strings.Join(conditions, " AND ") + " ORDER BY l." + lp + " NULLS LAST"

	if kind == "SEMI" || kind == "ANTI" {
		return s.materializeRows(ctx, name, left, lp, "SELECT l.*"+from)
	}

	// В отличие от semi и anti, здесь все значения перечитываются из DuckDB.
	if err := s.checkJoinTimes(ctx, leftRelation, left); err != nil {
		return nil, err
	}

	if err := s.checkJoinTimes(ctx, rightRelation, right); err != nil {
		return nil, err
	}

	fields := make([]string, 0, len(leftFields)+len(rightFields)-len(rule.Keys))
	seen := make(map[string]bool, len(leftFields))

	for _, c := range left.Columns {
		field := quoteIdentifier(c.Name)
		selection := "l." + field

		if key := leftKeys[c.Name]; key != "" &&
			(kind == "RIGHT" || kind == "FULL") {
			selection = "coalesce(" + selection + ", r." +
				quoteIdentifier(key) + ") AS " + field
		}

		seen[IdentifierKey(c.Name)] = true

		fields = append(fields, selection)
	}

	for _, c := range right.Columns {
		if rightKeys[c.Name] {
			continue
		}

		if seen[IdentifierKey(c.Name)] {
			return nil, errJoin
		}

		fields = append(fields, "r."+quoteIdentifier(c.Name))
	}

	query := "SELECT " + strings.Join(fields, ", ") + from + ", r." + rp

	return s.materialize(ctx, name, query, nil, true)
}

func joinFields(input *table.Table) map[string]int {
	fields := make(map[string]int, len(input.Columns))
	seen := make(map[string]bool, len(input.Columns))

	for i, c := range input.Columns {
		id := IdentifierKey(c.Name)
		if seen[id] || strings.TrimSpace(c.Name) == "" ||
			strings.ContainsRune(c.Name, 0) {
			return nil
		}

		seen[id] = true
		fields[c.Name] = i
	}

	return fields
}

func (s *Session) checkJoinTimes(
	ctx context.Context,
	relation string,
	input *table.Table,
) error {
	for i, c := range input.Columns {
		if c.Type != table.DateTime && c.Type != table.Duration {
			continue
		}

		if _, err := s.comparableType(ctx, relation, input, i); err != nil {
			return err
		}
	}

	return nil
}
