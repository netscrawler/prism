package dsl

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"maps"
	"math/big"
	"slices"
	"strings"
)

// Change описывает замену, добавление или удаление значения по пути JSON Pointer.
type Change struct {
	Path       string `json:"path"`
	OldPresent bool   `json:"old_present"`
	NewPresent bool   `json:"new_present"`
	OldValue   any    `json:"old_value"`
	NewValue   any    `json:"new_value"`
}

// Diff возвращает отсортированные изменения между двумя JSON-документами.
// Для некорректного JSON возвращает nil.
func Diff(a, b json.RawMessage) []Change {
	oldValue, oldOK := decodeDiffJSON(a)
	newValue, newOK := decodeDiffJSON(b)

	if !oldOK || !newOK {
		return nil
	}

	changes := appendDiff(make([]Change, 0), "", oldValue, newValue, true, true)
	slices.SortFunc(
		changes,
		func(a, b Change) int { return cmp.Compare(a.Path, b.Path) },
	)

	return changes
}

func decodeDiffJSON(raw json.RawMessage) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var value any

	if err := dec.Decode(&value); err != nil {
		return nil, false
	}

	return value, errors.Is(dec.Decode(new(any)), io.EOF)
}

func appendDiff(
	changes []Change,
	path jsontext.Pointer,
	oldValue, newValue any,
	oldPresent, newPresent bool,
) []Change {
	oldObject, oldIsObject := oldValue.(map[string]any)
	newObject, newIsObject := newValue.(map[string]any)

	if oldIsObject && newIsObject {
		for key, oldField := range oldObject {
			newField, present := newObject[key]

			changes = appendDiff(
				changes,
				path.AppendToken(key),
				oldField,
				newField,
				true,
				present,
			)
		}

		for key, newField := range newObject {
			if _, present := oldObject[key]; !present {
				changes = appendDiff(
					changes,
					path.AppendToken(key),
					nil,
					newField,
					false,
					true,
				)
			}
		}

		return changes
	}

	if oldPresent == newPresent && equalDiffJSON(oldValue, newValue) {
		return changes
	}

	return append(changes, Change{
		Path:       string(path),
		OldPresent: oldPresent,
		NewPresent: newPresent,
		OldValue:   oldValue,
		NewValue:   newValue,
	})
}

func equalDiffJSON(a, b any) bool {
	switch a := a.(type) {
	case map[string]any:
		b, ok := b.(map[string]any)

		return ok && maps.EqualFunc(a, b, equalDiffJSON)

	case []any:
		b, ok := b.([]any)

		return ok && slices.EqualFunc(a, b, equalDiffJSON)

	case json.Number:
		b, ok := b.(json.Number)

		return ok &&
			(a == b || normalizeDiffNumber(a) == normalizeDiffNumber(b))

	default:
		return a == b
	}
}

// Храним степень отдельно, чтобы большие показатели не раздували число.
func normalizeDiffNumber(number json.Number) string {
	mantissa, power, _ := strings.Cut(strings.ToLower(number.String()), "e")
	mantissa, negative := strings.CutPrefix(mantissa, "-")
	integer, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(integer+fraction, "0")

	if digits == "" {
		return "0"
	}

	coefficient := strings.TrimRight(digits, "0")

	var exponent big.Int

	if power != "" {
		exponent.SetString(power, 10)
	}

	exponent.Add(
		&exponent,
		big.NewInt(int64(len(digits)-len(coefficient)-len(fraction))),
	)

	if negative {
		coefficient = "-" + coefficient
	}

	return coefficient + "e" + exponent.String()
}
