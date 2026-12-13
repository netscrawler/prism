package expr

import (
	"errors"
	"fmt"
	"strings"

	"github.com/antlr4-go/antlr/v4"
	"github.com/google/cel-go/parser/gen"
)

// ParseSubstitutions извлекает выражения из подстановок ${…} в порядке появления.
func ParseSubstitutions(text string) ([]string, error) {
	var expressions []string

	err := scanSubstitutions(
		antlr.NewInputStream(text),
		func(_, _ int, expression string) error {
			expressions = append(expressions, expression)

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return expressions, nil
}

// Interpolate раскрывает подстановки ${…}, сохраняя текст между выражениями.
func Interpolate(
	text string,
	evaluate func(string) (string, error),
) (string, error) {
	if !strings.Contains(text, "${") {
		return text, nil
	}

	input := antlr.NewInputStream(text)

	var result strings.Builder

	end := 0

	err := scanSubstitutions(
		input,
		func(start, next int, expression string) error {
			value, err := evaluate(expression)
			if err != nil {
				return err
			}

			result.WriteString(input.GetText(end, start-1))
			result.WriteString(value)

			end = next

			return nil
		},
	)
	if err != nil {
		return "", err
	}

	result.WriteString(input.GetText(end, input.Size()-1))

	return result.String(), nil
}

func scanSubstitutions(
	input *antlr.InputStream,
	visit func(int, int, string) error,
) error {
	for input.LA(1) != antlr.TokenEOF {
		if input.LA(1) != '$' || input.LA(2) != '{' {
			input.Consume()

			continue
		}

		start := input.Index()

		input.Consume()
		input.Consume()

		expression, err := readSubstitution(input)
		if err != nil {
			return fmt.Errorf(
				"substitution at character %d: %w",
				start+1,
				err,
			)
		}

		if err := visit(start, input.Index(), expression); err != nil {
			return err
		}
	}

	return nil
}

func readSubstitution(input *antlr.InputStream) (string, error) {
	start := input.Index()
	lexer := gen.NewCELLexer(input)

	lexer.RemoveErrorListeners()

	closing := []int{gen.CELLexerRBRACE}

	for {
		token := lexer.NextToken()
		switch token.GetTokenType() {
		case gen.CELLexerLPAREN:
			closing = append(closing, gen.CELLexerRPAREN)
		case gen.CELLexerLBRACKET:
			closing = append(closing, gen.CELLexerRPRACKET)
		case gen.CELLexerLBRACE:
			closing = append(closing, gen.CELLexerRBRACE)
		case gen.CELLexerRPAREN, gen.CELLexerRPRACKET, gen.CELLexerRBRACE:
			if token.GetTokenType() != closing[len(closing)-1] {
				return "", fmt.Errorf(
					"unexpected closing delimiter %q",
					token.GetText(),
				)
			}

			closing = closing[:len(closing)-1]
			if len(closing) == 0 {
				return input.GetText(start, token.GetStart()-1), nil
			}

		case antlr.TokenEOF:
			return "", errors.New("missing closing delimiter")
		}
	}
}
