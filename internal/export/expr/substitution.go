package expr

import (
	"errors"
	"fmt"

	"github.com/antlr4-go/antlr/v4"
	"github.com/google/cel-go/parser/gen"
)

// ParseSubstitutions извлекает выражения из подстановок ${…} в порядке появления.
func ParseSubstitutions(text string) ([]string, error) {
	input := antlr.NewInputStream(text)

	var expressions []string

	for input.LA(1) != antlr.TokenEOF {
		if input.LA(1) != '$' || input.LA(2) != '{' {
			input.Consume()

			continue
		}

		position := input.Index() + 1

		input.Consume()
		input.Consume()

		expression, err := readSubstitution(input)
		if err != nil {
			return nil, fmt.Errorf(
				"substitution at character %d: %w",
				position,
				err,
			)
		}

		expressions = append(expressions, expression)
	}

	return expressions, nil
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
