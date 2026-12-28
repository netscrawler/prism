package duck

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"
)

// JoinRule задаёт вид соединения и пары полей, равенство которых требуется одновременно.
type JoinRule struct {
	Cross    bool      `json:"-"` // Только для xf.join.cross.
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
	a := newJoinSide(leftSource, "l", left)
	b := newJoinSide(rightSource, "r", right)

	kind := joinKinds[rule.JoinType]

	var cond joinCondition

	from := " FROM " + a.rows

	if rule.Cross {
		if rule.JoinType != "" || len(rule.Keys) != 0 {
			return nil, errJoin
		}

		from += " CROSS JOIN " + b.rows
	} else {
		if kind == "" {
			return nil, errJoin
		}

		var err error

		cond, err = s.joinOn(ctx, a, b, rule.Keys)
		if err != nil {
			return nil, err
		}

		from += " " + kind + " JOIN " + b.rows + " ON " + cond.sql
	}

	from += " ORDER BY l." + a.position + " NULLS LAST"

	if kind == "SEMI" || kind == "ANTI" {
		return s.materializeRows(ctx, name, left, a.position, "SELECT l.*"+from)
	}

	// В отличие от semi и anti, здесь все значения перечитываются из DuckDB.
	if err := s.checkJoinTimes(ctx, a.relation, left); err != nil {
		return nil, err
	}

	if err := s.checkJoinTimes(ctx, b.relation, right); err != nil {
		return nil, err
	}

	fields := make([]string, 0, len(a.fields)+len(b.fields)-len(rule.Keys))
	seen := make(map[string]bool, len(a.fields))

	for _, c := range left.Columns {
		field := quoteIdentifier(c.Name)
		selection := "l." + field

		if key := cond.leftKeys[c.Name]; key != "" &&
			(kind == "RIGHT" || kind == "FULL") {
			selection = "coalesce(" + selection + ", r." +
				quoteIdentifier(key) + ") AS " + field
		}

		seen[IdentifierKey(c.Name)] = true

		fields = append(fields, selection)
	}

	for _, c := range right.Columns {
		if cond.rightKeys[c.Name] {
			continue
		}

		if seen[IdentifierKey(c.Name)] {
			return nil, errJoin
		}

		fields = append(fields, "r."+quoteIdentifier(c.Name))
	}

	query := "SELECT " + strings.Join(fields, ", ") + from + ", r." + b.position

	return s.materialize(ctx, name, query, nil, true)
}

type joinSide struct {
	table                           *table.Table
	fields                          map[string]int
	relation, alias, rows, position string
}

func newJoinSide(source, alias string, data *table.Table) joinSide {
	relation := "memory.main." + quoteIdentifier(source)
	rows, position := indexedRows(relation, data)

	return joinSide{
		table:    data,
		fields:   joinFields(data),
		relation: relation,
		alias:    alias,
		rows:     rows + " " + alias,
		position: position,
	}
}

type joinCondition struct {
	sql       string
	leftKeys  map[string]string
	rightKeys map[string]bool
}

func (s *Session) joinOn(
	ctx context.Context,
	left, right joinSide,
	keys []JoinKey,
) (joinCondition, error) {
	if len(keys) == 0 {
		return joinCondition{}, errJoin
	}

	leftKeys := make(map[string]string)
	rightKeys := make(map[string]bool)
	conditions := make([]string, 0, len(keys))

	for _, key := range keys {
		a, lok := left.fields[key.Left]
		b, rok := right.fields[key.Right]

		if !lok || !rok || leftKeys[key.Left] != "" || rightKeys[key.Right] {
			return joinCondition{}, errJoin
		}

		lt, err := s.comparableType(ctx, left.relation, left.table, a)
		if err != nil {
			return joinCondition{}, err
		}

		rt, err := s.comparableType(ctx, right.relation, right.table, b)
		if err != nil {
			return joinCondition{}, err
		}

		if lt != rt {
			return joinCondition{}, errJoin
		}

		leftKeys[key.Left] = key.Right
		rightKeys[key.Right] = true
		conditions = append(
			conditions,
			left.alias+"."+quoteIdentifier(
				key.Left,
			)+" = "+right.alias+"."+quoteIdentifier(
				key.Right,
			),
		)
	}

	return joinCondition{
		sql:       strings.Join(conditions, " AND "),
		leftKeys:  leftKeys,
		rightKeys: rightKeys,
	}, nil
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
