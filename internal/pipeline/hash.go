package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"math"
	"strconv"
	"time"

	"support_bot/internal/export/table"
)

var finalHashMarshalers = json.JoinMarshalers(
	json.MarshalFunc(hashFloat),
	json.MarshalFunc(func(value float32) ([]byte, error) {
		return hashFloat(float64(value))
	}),
	json.MarshalFunc(func(value time.Time) ([]byte, error) {
		return json.Marshal(value.UTC().Format(time.RFC3339Nano))
	}),
	json.MarshalFunc(func(value time.Duration) ([]byte, error) {
		return strconv.AppendInt(nil, value.Nanoseconds(), 10), nil
	}),
)

// HashFinal возвращает SHA-256 канонического JSON итоговых таблиц или пустую строку при ошибке кодирования.
func HashFinal(tables map[string]*table.Table) string {
	hash := sha256.New()
	if err := json.MarshalWrite(
		hash,
		tables,
		json.Deterministic(true),
		json.WithMarshalers(finalHashMarshalers),
	); err != nil {
		return ""
	}

	return hex.EncodeToString(hash.Sum(nil))
}

func hashFloat(value float64) ([]byte, error) {
	const bits = 64

	if math.IsNaN(value) || math.IsInf(value, 0) {
		// DuckDB поддерживает нечисловые значения, для которых в JSON нет числовых литералов.
		return json.Marshal(strconv.FormatFloat(value, 'g', -1, bits))
	}

	return strconv.AppendFloat(nil, value, 'g', -1, bits), nil
}
