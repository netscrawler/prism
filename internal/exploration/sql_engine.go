package exploration

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/processor/duck"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Один завершающий разделитель и комментарии не входят в подзапрос.
func statement(query string) ([]*pg.ScanToken, error) {
	if strings.ContainsRune(query, 0) {
		return nil, ErrInvalidSQL
	}

	scan, err := pg.Scan(query)
	if err != nil {
		return nil, ErrInvalidSQL
	}

	tokens := slices.DeleteFunc(scan.GetTokens(), func(t *pg.ScanToken) bool {
		return t.GetToken() == pg.Token_C_COMMENT ||
			t.GetToken() == pg.Token_SQL_COMMENT
	})
	if len(tokens) > 0 &&
		tokens[len(tokens)-1].GetToken() == pg.Token_ASCII_59 {
		tokens = tokens[:len(tokens)-1]
	}

	if len(tokens) == 0 ||
		slices.ContainsFunc(
			tokens,
			func(t *pg.ScanToken) bool { return t.GetToken() == pg.Token_ASCII_59 },
		) {
		return nil, ErrInvalidSQL
	}

	return tokens, nil
}

func limitedRead(sql string, limit int64) string {
	return fmt.Sprintf(
		"SELECT * FROM (\n%s\n) AS prism_result LIMIT %d",
		sql,
		limit,
	)
}

// Разбираем имена по токенам PostgreSQL, чтобы сохранить литералы в dollar quotes.
func (req SQLRequest) bindPostgres() (string, []any, error) {
	tokens, err := statement(req.SQL)
	if err != nil {
		return "", nil, err
	}

	var (
		text   strings.Builder
		values []any
	)

	indexes := make(map[string]int)

	start := tokens[0].GetStart()

	for i, token := range tokens {
		if token.GetToken() == pg.Token_PARAM {
			return "", nil, ErrInvalidSQL
		}

		if i == 0 || tokens[i-1].GetToken() != pg.Token_Op ||
			tokens[i-1].GetEnd() != token.GetStart() {
			continue
		}

		op := req.SQL[tokens[i-1].GetStart():token.GetStart()]
		name := req.SQL[token.GetStart():token.GetEnd()]

		if !strings.HasSuffix(op, "@") || strings.HasSuffix(op, "@@") ||
			!paramName.MatchString(name) {
			continue
		}

		value, ok := req.Params[name]
		if !ok {
			return "", nil, ErrInvalidSQL
		}

		if indexes[name] == 0 {
			values = append(values, value)
			indexes[name] = len(values)
		}

		text.WriteString(req.SQL[start : token.GetStart()-1])
		text.WriteByte('$')
		text.WriteString(strconv.Itoa(indexes[name]))

		start = token.GetEnd()
	}

	text.WriteString(req.SQL[start:tokens[len(tokens)-1].GetEnd()])

	return text.String(), values, nil
}

func (req SQLRequest) postgres(
	ctx context.Context,
	entry connection.Entry,
	limit int64,
) (*table.Table, error) {
	query, values, err := req.bindPostgres()
	if err != nil {
		return nil, err
	}

	tree, err := pg.Parse(query)
	if err != nil || len(tree.GetStmts()) != 1 {
		return nil, ErrInvalidSQL
	}

	root := tree.GetStmts()[0].GetStmt()
	if explain := root.GetExplainStmt(); explain != nil {
		root = explain.GetQuery()
	} else {
		query = limitedRead(query, limit)
	}

	if root.GetSelectStmt() == nil ||
		protorange.Range(root.ProtoReflect(), checkRead) != nil {
		return nil, ErrInvalidSQL
	}

	data, err := postgres.ReadSQL(ctx, entry, query, values)
	if err != nil {
		return nil, err
	}

	// Текстовый EXPLAIN выдаёт по строке на узел плана.
	if int64(len(data.Rows)) > limit {
		data.Rows = data.Rows[:limit]
	}

	return data, nil
}

// READ ONLY не защищает от вызова функций с внешними побочными эффектами.
func checkRead(path protopath.Values) error {
	msg, ok := path.Index(-1).Value.Interface().(protoreflect.Message)
	if !ok {
		return nil
	}

	switch node := msg.Interface().(type) {
	case *pg.InsertStmt,
		*pg.UpdateStmt,
		*pg.DeleteStmt,
		*pg.MergeStmt,
		*pg.IntoClause,
		*pg.LockingClause:
		return ErrInvalidSQL
	case *pg.FuncCall:
		names := node.GetFuncname()
		if len(names) == 2 && names[0].GetString_().GetSval() == "pg_catalog" {
			names = names[1:]
		}

		if len(names) != 1 ||
			!slices.Contains(readFunctions, names[0].GetString_().GetSval()) {
			return ErrInvalidSQL
		}
	}

	return nil
}

var readFunctions = strings.Fields(`
 abs avg ceil ceiling count floor max min mod power round sqrt sum trunc
 bool_and bool_or every stddev stddev_pop stddev_samp variance var_pop var_samp
 corr covar_pop covar_samp percentile_cont percentile_disc mode
 array_agg array_length cardinality generate_series unnest
 concat concat_ws left length lower ltrim regexp_replace replace right rtrim
 split_part string_agg strpos substr substring trim btrim upper
 age date_part date_trunc extract make_date now to_char to_date to_timestamp timezone
 dense_rank first_value lag last_value lead nth_value ntile rank row_number percent_rank cume_dist
 json_agg jsonb_agg json_build_object jsonb_build_object json_array_elements jsonb_array_elements
 pg_sleep
`)

func (req SQLRequest) local(
	ctx context.Context,
	db *duck.Session,
	limit int64,
) (*table.Table, error) {
	tokens, err := statement(req.SQL)
	if err != nil {
		return nil, err
	}

	query := req.SQL[tokens[0].GetStart():tokens[len(tokens)-1].GetEnd()]
	switch tokens[0].GetToken() {
	case pg.Token_CREATE:
		if len(tokens) < 4 ||
			(tokens[1].GetToken() != pg.Token_TEMP && tokens[1].GetToken() != pg.Token_TEMPORARY) ||
			tokens[2].GetToken() != pg.Token_TABLE {
			return nil, ErrInvalidSQL
		}

	case pg.Token_UPDATE, pg.Token_DELETE_P, pg.Token_INSERT:
	case pg.Token_EXPLAIN:
		tokens = tokens[1:]

		prefix := "EXPLAIN "

		if len(tokens) > 0 && tokens[0].GetToken() == pg.Token_ANALYZE {
			tokens = tokens[1:]

			prefix += "ANALYZE "
		}

		if len(tokens) == 0 {
			return nil, ErrInvalidSQL
		}

		query = prefix + limitedRead(
			req.SQL[tokens[0].GetStart():tokens[len(tokens)-1].GetEnd()],
			limit,
		)

	case pg.Token_SELECT,
		pg.Token_WITH,
		pg.Token_FROM,
		pg.Token_TABLE,
		pg.Token_VALUES,
		pg.Token_ASCII_40:
		return db.ReadSQL(ctx, limitedRead(query, limit), req.Params)
	default:
		return nil, ErrInvalidSQL
	}

	return db.LocalCommand(ctx, query, req.Params)
}
