package duck

import (
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	duckdb "github.com/duckdb/duckdb-go/v2"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (s *Session) enableStripHTML() error {
	if s.stripHTMLReady {
		return nil
	}

	typ, err := duckdb.NewTypeInfo(duckdb.TYPE_VARCHAR)
	if err != nil {
		return err
	}

	if err := duckdb.RegisterScalarUDF(
		s.conn,
		"prism_strip_html",
		&stripHTMLFunc{typ},
	); err != nil {
		return err
	}

	s.stripHTMLReady = true

	return nil
}

type stripHTMLFunc struct{ typ duckdb.TypeInfo }

func (f *stripHTMLFunc) Config() duckdb.ScalarFuncConfig {
	return duckdb.ScalarFuncConfig{
		InputTypeInfos: []duckdb.TypeInfo{f.typ},
		ResultTypeInfo: f.typ,
	}
}

func (f *stripHTMLFunc) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: stripHTML}
}

func stripHTML(args []driver.Value) (any, error) {
	value, ok := args[0].(string)
	if !ok {
		return nil, errors.New("duckdb: expected HTML string")
	}

	if !strings.Contains(value, "<") {
		return html.UnescapeString(value), nil
	}

	z := html.NewTokenizer(strings.NewReader(value))

	var (
		out            strings.Builder
		skip, separate bool
	)

	for {
		token := z.Next()
		switch token {
		case html.ErrorToken:
			if err := z.Err(); !errors.Is(err, io.EOF) {
				return nil, err
			}

			return out.String(), nil

		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			tag, _ := z.TagName()
			switch atom.Lookup(tag) {
			case atom.Script, atom.Style:
				skip = token != html.EndTagToken
			case atom.Address,
				atom.Article,
				atom.Aside,
				atom.Blockquote,
				atom.Body,
				atom.Br,
				atom.Caption,
				atom.Dd,
				atom.Details,
				atom.Dialog,
				atom.Div,
				atom.Dl,
				atom.Dt,
				atom.Fieldset,
				atom.Figcaption,
				atom.Figure,
				atom.Footer,
				atom.Form,
				atom.H1,
				atom.H2,
				atom.H3,
				atom.H4,
				atom.H5,
				atom.H6,
				atom.Header,
				atom.Hgroup,
				atom.Hr,
				atom.Legend,
				atom.Li,
				atom.Main,
				atom.Menu,
				atom.Nav,
				atom.Ol,
				atom.P,
				atom.Pre,
				atom.Search,
				atom.Section,
				atom.Summary,
				atom.Table,
				atom.Td,
				atom.Th,
				atom.Tr,
				atom.Ul:
				separate = out.Len() > 0
			default:
				continue
			}

		case html.TextToken:
			if skip {
				continue
			}

			// Raw сохраняет исходные переводы строк, Text заменил бы CRLF на LF.
			text := html.UnescapeString(string(z.Raw()))
			if separate {
				last, _ := utf8.DecodeLastRuneInString(out.String())
				first, _ := utf8.DecodeRuneInString(text)

				if !unicode.IsSpace(last) && !unicode.IsSpace(first) {
					out.WriteByte(' ')
				}

				separate = false
			}

			out.WriteString(text)

		default:
			continue
		}
	}
}
