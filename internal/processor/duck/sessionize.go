package duck

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"prism/internal/export/table"
)

// SessionizeRule делит события каждой группы по паузам между соседними событиями.
type SessionizeRule struct {
	TimeColumn    string      `json:"time_column"`
	GroupBy       []string    `json:"group_by"`
	Gap           json.Number `json:"gap"`
	GapUnit       string      `json:"gap_unit"`
	SessionColumn string      `json:"session_column"`
	EmitSeq       *bool       `json:"emit_seq"`
	SeqColumn     string      `json:"seq_column"`
}

// При целочисленной разнице в наносекундах дробную часть порога можно отбросить.
func (rule SessionizeRule) gapNS() (string, error) {
	unit := map[string]time.Duration{"seconds": time.Second, "minutes": time.Minute, "hours": time.Hour}[cmp.Or(rule.GapUnit, "minutes")]
	value, ok := new(big.Rat).SetString(rule.Gap.String())

	if !ok || value.Sign() <= 0 || unit == 0 {
		return "", errWindow
	}

	value.Mul(value, big.NewRat(int64(unit), 1))

	gap := new(big.Int).Quo(value.Num(), value.Denom())
	if gap.BitLen() > 127 {
		// Максимальная разница двух TIMESTAMP в наносекундах занимает 74 бита.
		return "1::HUGEINT << 74", nil
	}

	return gap.String(), nil
}

// Sessionize возвращает исходные строки с номерами сессий и событий.
func (s *Session) Sessionize(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule SessionizeRule,
) (*table.Table, error) {
	gap, err := rule.gapNS()
	if err != nil {
		return nil, err
	}

	names := []string{cmp.Or(rule.SessionColumn, "session_id")}
	if rule.EmitSeq == nil || *rule.EmitSeq {
		names = append(names, cmp.Or(rule.SeqColumn, "session_seq"))
	}

	for i, n := range names {
		key := IdentifierKey(n)
		if strings.TrimSpace(n) == "" || strings.ContainsRune(n, 0) ||
			(i > 0 && key == IdentifierKey(names[0])) ||
			slices.ContainsFunc(
				input.Columns,
				func(c table.Column) bool { return IdentifierKey(c.Name) == key },
			) {
			return nil, errWindow
		}
	}

	relation := "memory.main." + quoteIdentifier(source)

	partition, err := s.orderSQL(
		ctx,
		relation,
		"",
		input,
		OrderRule{GroupBy: rule.GroupBy},
	)
	if err != nil {
		return nil, err
	}

	stamp, err := s.eventTime(ctx, relation, input, rule.TimeColumn)
	if err != nil {
		return nil, err
	}

	indexed, position := indexedRows(relation, input)
	columns := "sid AS " + quoteIdentifier(names[0])

	if len(names) == 2 {
		columns += ", row_number() OVER (PARTITION BY grp, sid ORDER BY ts, pos) AS " + quoteIdentifier(
			names[1],
		)
	}

	limit := ""
	if len(input.Rows) > windowLimit {
		limit = "QUALIFY count(*) OVER (PARTITION BY grp) <= 100000 OR error('window limit 100000')"
	}

	// Отдельный расчёт по позициям исключает конфликты служебных полей с именами пользователя.
	query := fmt.Sprintf(`WITH events AS (
		SELECT %[1]s AS pos, min(%[1]s) OVER (%[2]s) AS grp, %[3]s AS ts FROM %[4]s
	), flags AS (
		SELECT *, CASE WHEN ts - lag(ts) OVER w <= (%[5]s) THEN 0 ELSE 1 END AS start
		FROM events WINDOW w AS (PARTITION BY grp ORDER BY ts, pos)
	), sessions AS (
		SELECT *, sum(start) OVER (PARTITION BY grp ORDER BY ts, pos)::BIGINT AS sid FROM flags
	)
	SELECT * FROM %[6]s POSITIONAL JOIN (
		SELECT %[7]s FROM sessions %[8]s ORDER BY sessions.pos
	)`, position, partition, stamp, indexed, gap, relation, columns, limit)

	return s.materializeWindow(ctx, name, input, query, false)
}

func (s *Session) eventTime(
	ctx context.Context,
	relation string,
	input *table.Table,
	field string,
) (string, error) {
	i := slices.IndexFunc(
		input.Columns,
		func(c table.Column) bool { return c.Name == field },
	)
	if i < 0 || strings.ContainsRune(field, 0) {
		return "", errWindow
	}

	typ, err := s.comparableType(ctx, relation, input, i)
	if err != nil {
		return "", err
	}

	col := quoteIdentifier(field)

	var stamp string

	switch {
	case typ == typeVarchar:
		// Переводим целые секунды и дробь отдельно: TIMESTAMPTZ теряет наносекунды.
		const pattern = `'[0-9]{4}-[0-9]{2}-[0-9]{2}[T ]([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])?'`

		stamp = "CASE WHEN regexp_full_match(" + col + ", " + pattern + ") THEN " +
			"epoch_us(try_cast(left(" + col + ", 19) || coalesce(nullif(regexp_extract(" + col +
			`, '[+-][0-9]{2}:[0-9]{2}$'), ''), 'Z') AS TIMESTAMPTZ))::HUGEINT * 1000 + ` +
			"rpad(regexp_extract(" + col + `, '\.([0-9]+)', 1), 9, '0')::BIGINT END`

	case typ == typeTimestampNS:
		stamp = "epoch_ns(" + col + ")::HUGEINT"
	case input.Columns[i].Type == table.DateTime:
		stamp = "epoch_us(" + col + ")::HUGEINT * 1000"
	default:
		return "", errWindow
	}

	return "coalesce(" + stamp + ", error('invalid event time'))", nil
}
