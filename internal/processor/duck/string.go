package duck

import (
	"cmp"
	"context"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"prism/internal/component"
	"prism/internal/export/table"
)

const (
	matchContains = "contains"
	urlHost       = "host"
	padLeft       = "left"
	dateTrunc     = "xf.dt.trunc"
	dateBin       = "xf.dt.bin"
	dateEpoch     = "xf.dt.epoch"
	dateZone      = "xf.dt.tz"
	numAbs        = "xf.num.abs"
	numBucket     = "xf.num.bucketize"
	numLog        = "xf.num.log"
	numMod        = "xf.num.mod"
	numPower      = "xf.num.power"
	numRound      = "xf.num.round"
	numSqrt       = "xf.num.sqrt"
)

// StringRule преобразует одно поле на месте либо добавляет результат справа.
type StringRule struct {
	component.BucketOptions

	Operation    string   `json:"-"`
	Table        string   `json:"table"`
	Column       string   `json:"column"`
	OutputColumn string   `json:"output_column"`
	Search       string   `json:"search"`
	Replacement  string   `json:"replacement"`
	Needle       string   `json:"needle"`
	Algorithm    string   `json:"algorithm"`
	Separator    string   `json:"separator"`
	Format       string   `json:"format"`
	Pattern      string   `json:"pattern"`
	Decimals     float64  `json:"decimals"`
	Base         *float64 `json:"base"`
	Exponent     *float64 `json:"exponent"`
	GroupIndex   float64  `json:"group_index"`
	GroupNames   string   `json:"group_names"`
	Suffix       string   `json:"suffix"`
	Kind         string   `json:"kind"`
	Mode         string   `json:"mode"`
	Side         string   `json:"side"`
	Fill         string   `json:"fill"`
	Unit         string   `json:"unit"`
	Timezone     string   `json:"timezone"`
	Amount       *float64 `json:"amount"`
	Count        *float64 `json:"count"`
	Start        *float64 `json:"start"`
	Length       *float64 `json:"length"`

	Divisor         string `json:"divisor"`
	OnPrecisionLoss string `json:"on_precision_loss"`

	Delimiter     string `json:"delimiter"`
	OutputColumns string `json:"output_columns"`
	DropSource    bool   `json:"drop_source"`
}

// AddedColumn возвращает имя нового поля или пустую строку для замены исходного.
func (rule StringRule) AddedColumn() string {
	if rule.OutputColumn != "" {
		return rule.OutputColumn
	}

	switch rule.Operation {
	case "xf.text.base64":
		return rule.Column + "_" + cmp.Or(rule.Mode, "encode")
	case "xf.url.parse":
		return rule.Column + "_" + cmp.Or(rule.Kind, urlHost)
	case "xf.text.match":
		return rule.Column + "_" + cmp.Or(rule.Mode, matchContains)
	case "xf.hash":
		return rule.Column + "_hash"
	}

	return ""
}

// TransformString сохраняет физический тип результата для следующих SQL-узлов.
func (s *Session) TransformString(
	ctx context.Context,
	name, source string,
	rule StringRule,
) (*table.Table, error) {
	field := quoteIdentifier(rule.Column)

	var (
		expr string
		args []driver.NamedValue
	)

	switch rule.Operation {
	case "xf.text.tocolumns":
		var query strings.Builder

		query.WriteString("SELECT *")

		if rule.DropSource {
			query.WriteString(" EXCLUDE (" + field + ")")
		}

		parts := "string_split(" + field + "::VARCHAR, $1)"
		for i, output := range component.ParseColumnNames(rule.OutputColumns) {
			part := parts + "[" + strconv.Itoa(i+1) + "]"
			query.WriteString(
				", nullif(" + part + ", '') AS " + quoteIdentifier(output),
			)
		}

		query.WriteString(" FROM memory.main." + quoteIdentifier(source))

		return s.materialize(ctx, name, query.String(),
			nil, false, driver.NamedValue{Ordinal: 1, Value: rule.Delimiter})

	case "xf.text.strip_html":
		if err := s.enableStripHTML(); err != nil {
			return nil, err
		}

		expr = "prism_strip_html(" + field + "::VARCHAR)"

	case numAbs, numBucket, numLog, numPower, numSqrt, numRound, numMod,
		"xf.dt.format",
		"xf.dt.extract",
		"xf.dt.add",
		dateTrunc,
		dateZone,
		dateEpoch,
		dateBin:
		typ, err := s.physicalType(
			ctx,
			"memory.main."+quoteIdentifier(source),
			field,
		)
		if err != nil {
			return nil, err
		}

		switch rule.Operation {
		case numAbs:
			expr = absExpression(field, typ)
		case numBucket:
			expr, args = rule.bucketExpression(field, typ)
		case numLog:
			expr, args = rule.logExpression(field, typ)
		case numSqrt:
			expr = sqrtExpression(field, typ)
		case numPower:
			expr, args = rule.powerExpression(field, typ)
		case numRound:
			expr = rule.roundExpression(field, typ)
		case numMod:
			var divisor string

			expr, divisor, err = rule.modExpression(field, typ)
			if err != nil {
				return nil, err
			}

			args = []driver.NamedValue{{Ordinal: 1, Value: divisor}}

		default:
			expr = rule.dateTimeExpression(field, typ)
		}

	case "xf.text.base64":
		var err error

		expr, err = s.base64SQL(ctx, source, field, rule.Mode)
		if err != nil {
			return nil, err
		}

	default:
		expr, args = rule.expression(field)
	}

	if expr == "" {
		return nil, errors.New("duckdb: invalid string transform")
	}

	projection := "* REPLACE (" + expr + " AS " + field + ")"
	if added := rule.AddedColumn(); added != "" {
		projection = "*, " + expr + " AS " + quoteIdentifier(added)
	}

	return s.materialize(
		ctx,
		name,
		"SELECT "+projection+" FROM memory.main."+quoteIdentifier(source),
		nil,
		rule.Operation == numAbs || rule.Operation == numBucket ||
			rule.Operation == numLog || rule.Operation == numPower ||
			rule.Operation == numSqrt || rule.Operation == numRound ||
			rule.Operation == numMod,
		args...,
	)
}

func numericField(field, typ string) bool {
	kind, _, err := outputType(typ, field)

	return err == nil && (kind == table.Integer || kind == table.Number)
}

func (rule StringRule) bucketExpression(
	field, typ string,
) (string, []driver.NamedValue) {
	if !numericField(field, typ) {
		return "", nil
	}

	bounds, labels, _, err := rule.Intervals()
	if err != nil {
		return "", nil
	}

	var expr strings.Builder

	args := make([]driver.NamedValue, 0, 2*len(bounds)+1)
	result := func(i int) string {
		if labels == nil {
			return strconv.Itoa(i) + "::BIGINT"
		}

		args = append(
			args,
			driver.NamedValue{Ordinal: len(args) + 1, Value: labels[i]},
		)

		return "?::VARCHAR"
	}

	value := field + "::DOUBLE"
	expr.WriteString("CASE WHEN isfinite(" + value + ") IS NOT TRUE THEN NULL")

	for i, bound := range bounds {
		args = append(
			args,
			driver.NamedValue{Ordinal: len(args) + 1, Value: bound},
		)

		expr.WriteString(" WHEN " + value + " < ?::DOUBLE THEN " + result(i))
	}

	expr.WriteString(" ELSE " + result(len(bounds)) + " END")

	return expr.String(), args
}

func (rule StringRule) logExpression(
	field, typ string,
) (string, []driver.NamedValue) {
	if !numericField(field, typ) {
		return "", nil
	}

	expr := "CASE WHEN " + field + " > 0 AND isfinite(" + field + "::DOUBLE) THEN ln(" + field + "::DOUBLE) END"
	if rule.Base == nil {
		return expr, nil
	}

	if !component.ValidLogBase(*rule.Base) {
		return "", nil
	}

	return expr + " / ln(?::DOUBLE)", []driver.NamedValue{
		{Ordinal: 1, Value: *rule.Base},
	}
}

func (rule StringRule) powerExpression(
	field, typ string,
) (string, []driver.NamedValue) {
	if !numericField(field, typ) {
		return "", nil
	}

	exponent := 2.0
	if rule.Exponent != nil {
		exponent = *rule.Exponent
	}

	if math.IsNaN(exponent) || math.IsInf(exponent, 0) {
		return "", nil
	}

	power := "power(" + field + "::DOUBLE, $1::DOUBLE)"
	expr := "CASE WHEN isfinite(" + field + "::DOUBLE) AND isfinite(" + power + ") THEN " + power + " END"

	return expr, []driver.NamedValue{{Ordinal: 1, Value: exponent}}
}

func sqrtExpression(field, typ string) string {
	if !numericField(field, typ) {
		return ""
	}

	return "CASE WHEN " + field + " >= 0 AND isfinite(" + field + "::DOUBLE) THEN sqrt(" + field + "::DOUBLE) END"
}

func absExpression(field, typ string) string {
	kind, _, err := outputType(typ, field)
	if err != nil || (kind != table.Integer && kind != table.Number) {
		return ""
	}

	switch {
	case typ == typeFloat || typ == typeDouble:
		return "CASE WHEN isfinite(" + field + ") THEN abs(" + field + "::DOUBLE) END"
	case kind == table.Integer || typ == typeHugeInt || typ == typeUHugeInt:
		// Модуль минимального BIGINT шире BIGINT, а не все HUGEINT помещаются в DECIMAL.
		return "abs(TRY_CAST(" + field + " AS DECIMAL(38,0)))"
	default:
		return "abs(" + field + ")"
	}
}

func (rule StringRule) roundExpression(field, typ string) string {
	if !numericField(field, typ) ||
		math.Abs(rule.Decimals) > component.MaxRoundDecimals ||
		math.Trunc(rule.Decimals) != rule.Decimals {
		return ""
	}

	if typ == typeFloat {
		field += "::DOUBLE"
	}

	expr := "round(" + field + ", " + strconv.Itoa(int(rule.Decimals)) + ")"
	if typ == typeFloat || typ == typeDouble {
		return "CASE WHEN isfinite(" + expr + ") THEN " + expr + " END"
	}

	return "TRY(" + expr + ")"
}

func (rule StringRule) expression(field string) (string, []driver.NamedValue) {
	value := field + "::VARCHAR"
	switch rule.Operation {
	case "xf.dt.parse":
		return dateTimeSQL(value, rule.Format), nil

	case "xf.text.padding":
		return rule.padding(value)

	case "xf.url.parse":
		return rule.urlParse(value)

	case "xf.regex":
		return rule.regexReplace(value)

	case "xf.regex.extract":
		return rule.regexExtract(value)

	case "xf.regex.match":
		return "regexp_matches(" + value + " COLLATE C, ?)", []driver.NamedValue{
			{Ordinal: 1, Value: rule.Pattern},
		}

	case "xf.text.replace":
		return rule.textReplace(value)

	case "xf.text.match":
		return rule.textMatch(value)

	case "xf.hash":
		switch algorithm := cmp.Or(rule.Algorithm, "md5"); algorithm {
		case "md5", "sha1", "sha256":
			return algorithm + "(" + value + ")", nil
		case "hash":
			// UBIGINT может не поместиться в знаковое целое Prism.
			return "hash(" + value + ")::VARCHAR", nil
		}

	case "xf.format":
		pattern, ok := component.PrintfPattern(rule.Pattern)
		if !ok {
			return "", nil
		}

		return "printf(?, " + field + ")", []driver.NamedValue{
			{Ordinal: 1, Value: pattern},
		}

	case "xf.split":
		return "string_split(" + value + ", ?)", []driver.NamedValue{
			{Ordinal: 1, Value: rule.Separator},
		}

	case "xf.concat":
		return "concat(" + value + ", ?)", []driver.NamedValue{
			{Ordinal: 1, Value: rule.Suffix},
		}

	case "xf.text.repeat":
		return rule.repeat(value)

	case "xf.text.reverse":
		return "reverse(" + value + ")", nil
	case "xf.text.slug":
		return slugSQL(value), nil
	case "xf.trim":
		return "trim(" + value + ")", nil
	case "xf.case":
		switch rule.Mode {
		case "", "upper":
			return "upper(" + value + ")", nil
		case "lower":
			return "lower(" + value + ")", nil
		case "title":
			return "array_to_string(list_transform(string_split(" + value + ", ' '), lambda w: upper(left(w, 1)) || lower(substring(w, 2))), ' ')", nil
		}

	case "xf.length":
		switch rule.Unit {
		case "", "characters":
			return "length(" + value + ")", nil
		case "bytes":
			return "octet_length(encode(" + value + "))", nil
		}

	case "xf.substring":
		return rule.substring(value)
	}

	return "", nil
}

func dateTimeFormat(format string) string {
	formats := component.DateTimeFormats()

	format = cmp.Or(format, formats[0])

	if !slices.Contains(formats, format) {
		return ""
	}

	return format
}

func (rule StringRule) dateTimeExpression(field, typ string) string {
	if rule.Operation == dateEpoch {
		switch rule.Mode {
		case "from":
			return fromEpoch(field, typ)
		case "", "to":
			rule.Unit = "epoch"
		default:
			return ""
		}
	}

	switch rule.Operation {
	case dateTrunc, dateZone, dateBin, dateEpoch:
		field = rule.finiteDateTime(field, typ)
	}

	if rule.Operation == dateZone {
		return rule.dateTimeZone(field, typ)
	}

	field = dateTimeOperand(field, typ)
	if field == "" {
		return ""
	}

	switch rule.Operation {
	case "xf.dt.add":
		return rule.dateAdd(field, typ)
	case dateBin:
		return rule.dateBin(field)
	case "xf.dt.extract", dateTrunc, dateEpoch:
		unit := dateTimeUnit(rule.Unit, component.DateTimeUnits())
		if unit == "" {
			return ""
		}

		args := "(" + quoteLiteral(unit) + ", " + field + ")"
		if rule.Operation == dateTrunc {
			return checkedDateTime("date_trunc"+args, typ)
		}

		return "date_part" + args
	}

	format := dateTimeFormat(rule.Format)
	if format == "" ||
		(typ != typeTimestampTZ && strings.HasSuffix(format, "%z")) {
		return ""
	}

	return "strftime(" + field + ", " + quoteLiteral(
		strings.Replace(format, "%z", "+00:00", 1),
	) + ")"
}

// try_strptime принимает неполные числа, epoch и infinity, а также смещения вроде +99:99.
var dateTimePattern = strings.NewReplacer(
	"%Y", "[0-9]{4}", "%m", "[0-9]{2}", "%d", "[0-9]{2}", ".", "[.]",
	"%H", "[0-9]{2}", "%M", "[0-9]{2}", "%S", "[0-9]{2}",
	"%z", "[+-]([01][0-9]|2[0-3]):[0-5][0-9]",
)

func dateTimeSQL(value, format string) string {
	format = dateTimeFormat(format)
	if format == "" {
		return ""
	}

	valid := "regexp_full_match(" + value + ", '" + dateTimePattern.Replace(
		format,
	) + "')"
	expr := "try_strptime(" + value + ", '" + format + "')"

	switch {
	case strings.HasSuffix(format, "%z"):
		// После сдвига в UTC год должен помещаться в JSON.
		valid += " AND " + expr + " BETWEEN TIMESTAMPTZ '0000-01-01 00:00:00+00' AND TIMESTAMPTZ '9999-12-31 23:59:59+00'"
	case !strings.Contains(format, "%H"):
		expr += "::DATE"
	}

	return "CASE WHEN " + valid + " THEN " + expr + " END"
}

func slugSQL(value string) string {
	// translate удаляет последние ь и ъ, а сочетания букв требуют replace.
	expr := "translate(lower(" + value + "), 'абвгдеёзийклмнопрстуфыэьъ', 'abvgdeeziyklmnoprstufye')"
	for _, pair := range [][2]string{
		{"ж", "zh"},
		{"х", "kh"},
		{"ц", "ts"},
		{"ч", "ch"},
		{"ш", "sh"},
		{"щ", "shch"},
		{"ю", "yu"},
		{"я", "ya"},
	} {
		expr = "replace(" + expr + ", '" + pair[0] + "', '" + pair[1] + "')"
	}

	return "trim(regexp_replace(" + expr + ", '[^a-z0-9]+', '-', 'g'), '-')"
}

func (rule StringRule) substring(value string) (string, []driver.NamedValue) {
	start := 1
	if rule.Start != nil {
		if !validRowNumber(*rule.Start) || *rule.Start < 1 {
			return "", nil
		}

		start = int(*rule.Start)
	}

	expr := "substring(" + value + ", " + strconv.Itoa(start)
	if rule.Length != nil {
		if !validRowNumber(math.Abs(*rule.Length)) {
			return "", nil
		}

		expr += ", " + strconv.Itoa(int(*rule.Length))
	}

	return expr + ")", nil
}

func (rule StringRule) repeat(value string) (string, []driver.NamedValue) {
	count := 2
	if rule.Count != nil {
		if !validRowNumber(*rule.Count) || *rule.Count > 1<<20 {
			return "", nil
		}

		count = int(*rule.Count)
	}

	n := strconv.Itoa(count)

	return limitText("strlen("+value+") * "+n, "repeat("+value+", "+n+")"), nil
}

func (rule StringRule) padding(value string) (string, []driver.NamedValue) {
	if rule.Length == nil || !validRowNumber(*rule.Length) ||
		*rule.Length < 1 || *rule.Length > 1024 {
		return "", nil
	}

	if utf8.RuneCountInString(rule.Fill) > 1024 ||
		strings.ContainsRune(rule.Fill, 0) {
		return "", nil
	}

	var fn string

	switch rule.Side {
	case "", padLeft:
		fn = "lpad"
	case "right":
		fn = "rpad"
	default:
		return "", nil
	}

	length := strconv.Itoa(int(*rule.Length))

	return fn + "(" + value + ", " + length + ", ?)", []driver.NamedValue{
		{Ordinal: 1, Value: cmp.Or(rule.Fill, " ")},
	}
}

func (rule StringRule) textMatch(value string) (string, []driver.NamedValue) {
	switch mode := cmp.Or(rule.Mode, matchContains); mode {
	case matchContains, "starts_with", "ends_with":
		return mode + "(" + value + " COLLATE C, ?)", []driver.NamedValue{
			{Ordinal: 1, Value: rule.Needle},
		}
	}

	return "", nil
}

func (rule StringRule) urlParse(value string) (string, []driver.NamedValue) {
	const pattern = `^(?:([A-Za-z][A-Za-z0-9+.-]*)://)?([^:/?#@\[\][:space:]\p{Z}\x{85}]*)(?::([0-9]+))?(/[^?#]*)?(?:\?([^#]*))?(?:#(.*))?$`

	parts := []string{"scheme", "host", "port", "path", "query", "fragment"}
	index := slices.Index(parts, cmp.Or(rule.Kind, urlHost))

	if index < 0 {
		return "", nil
	}

	group := strconv.Itoa(index + 1)

	// Иначе //user:pass@host распознаётся как путь при пустом хосте.
	address := "regexp_replace(" + value + " COLLATE C, '^//', '')"

	return "regexp_extract(" + address + ", ?, " + group + ")", []driver.NamedValue{
		{Ordinal: 1, Value: pattern},
	}
}

func limitText(size, result string) string {
	return "CASE WHEN " + size + " > 1048576 THEN error('text too long') ELSE " + result + " END"
}

func (rule StringRule) textReplace(value string) (string, []driver.NamedValue) {
	if rule.Search == "" {
		return "", nil
	}

	// Удаление совпадений позволяет вычислить размер в байтах до расширения строки.
	size := "strlen(" + value + ")"
	count := "(" + size + " - strlen(replace(" + value + ", $1, ''))) // strlen($1)"
	resultSize := size + " + (" + count + ") * (strlen($2) - strlen($1))"

	result := "replace(" + value + ", $1, $2)"

	return limitText(resultSize, result), []driver.NamedValue{
		{Ordinal: 1, Value: rule.Search},
		{Ordinal: 2, Value: rule.Replacement},
	}
}

func (rule StringRule) regexReplace(
	value string,
) (string, []driver.NamedValue) {
	literalBytes, groups, ok := component.ParseRegexReplacement(
		rule.Replacement,
	)
	if !ok {
		return "", nil
	}

	replace := func(token string) string {
		return "regexp_replace(" + value + " COLLATE C, $1, " + token + ", 'g')"
	}

	// Разница с удалением даёт суммарный размер одного токена без повторов.
	rest := "strlen(" + replace("''") + ")"
	size := rest
	add := func(token string, count int) {
		if count > 0 {
			delta := "(strlen(" + replace(token) + ") - " + rest + ")"

			size += " + " + delta + " * " + strconv.Itoa(count)
		}
	}
	add("'x'", literalBytes)

	for i, count := range groups {
		add(`'\`+strconv.Itoa(i)+"'", count)
	}

	return limitText(size, replace("$2")), []driver.NamedValue{
		{Ordinal: 1, Value: rule.Pattern},
		{Ordinal: 2, Value: rule.Replacement},
	}
}

func (rule StringRule) regexExtract(
	value string,
) (string, []driver.NamedValue) {
	prefix := "regexp_extract(" + value + " COLLATE C, "
	if rule.GroupNames == "" {
		if !validRowNumber(rule.GroupIndex) || rule.GroupIndex > 9 {
			return "", nil
		}

		index := strconv.Itoa(int(rule.GroupIndex))

		return prefix + "?, " + index + ")", []driver.NamedValue{
			{Ordinal: 1, Value: rule.Pattern},
		}
	}

	// Для определения типа STRUCT DuckDB требует постоянные шаблон и имена.
	names := component.ParseColumnNames(rule.GroupNames)
	for i, name := range names {
		names[i] = quoteLiteral(name)
	}

	list := strings.Join(names, ", ")

	return prefix + quoteLiteral(rule.Pattern) + ", [" + list + "])", nil
}

func quoteLiteral(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

// Проверяем до from_base64, чтобы DuckDB не включила значение в текст ошибки.
func (s *Session) base64SQL(
	ctx context.Context,
	source, field, mode string,
) (string, error) {
	relation := "memory.main." + quoteIdentifier(source)

	typ, err := s.physicalType(ctx, relation, field)
	if err != nil {
		return "", err
	}

	if typ != typeVarchar {
		return "", errors.New("duckdb: expected a text field")
	}

	switch mode {
	case "", "encode":
		return "base64(encode(" + field + "))", nil
	case "decode":
	default:
		return "", errors.New("duckdb: invalid base64 mode")
	}

	//nolint:gosec // Имена таблицы и поля экранированы через quoteIdentifier.
	query := "SELECT " + field + " FROM " + relation + " WHERE " + field + " IS NOT NULL"

	rows, err := s.conn.QueryContext(ctx, query)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	encoding := base64.StdEncoding.Strict()
	for rows.Next() {
		var value string

		if err := rows.Scan(&value); err != nil {
			return "", err
		}

		decoded, err := encoding.DecodeString(value)
		if err != nil || strings.ContainsAny(value, "\r\n") {
			return "", ErrInvalidBase64
		}

		if !utf8.Valid(decoded) {
			return "", ErrInvalidUTF8
		}
	}

	return "decode(from_base64(" + field + "))", rows.Err()
}
