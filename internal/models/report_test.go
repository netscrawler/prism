package models_test

import (
	"encoding/json"
	"strings"
	"testing"

	"support_bot/internal/models"
)

// TestReportJSON проверяет JSON-представление настроек отчёта.
func TestReportJSON_IgnoreEvaluateNotSerialized(t *testing.T) {
	b, err := json.Marshal(models.Report{Name: "r", IgnoreEvaluate: true})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(strings.ToLower(string(b)), "ignore") {
		t.Fatalf("IgnoreEvaluate leaked into JSON: %s", b)
	}
}

// TestReportJSON_Dedup проверяет JSON-представление настройки дедупликации.
func TestReportJSON_Dedup(t *testing.T) {
	var rep models.Report

	if err := json.Unmarshal(
		[]byte(`{"name":"a"}`),
		&rep,
	); err != nil ||
		rep.Dedup {
		t.Fatalf(
			"without dedup: Dedup = %v, err = %v, want false",
			rep.Dedup,
			err,
		)
	}

	if err := json.Unmarshal(
		[]byte(`{"name":"a","dedup":true}`),
		&rep,
	); err != nil ||
		!rep.Dedup {
		t.Fatalf("dedup:true: Dedup = %v, err = %v, want true", rep.Dedup, err)
	}

	b, err := json.Marshal(rep)
	if err != nil || !strings.Contains(string(b), `"dedup":true`) {
		t.Errorf("Marshal = %s, err = %v, want contains \"dedup\":true", b, err)
	}
}

// TestReport_UsesPeriod проверяет обнаружение параметров календарного периода.
func TestReport_UsesPeriod(t *testing.T) {
	t.Parallel()

	for _, usesPeriod := range []bool{false, true} {
		if got := (models.Report{DSLUsesPeriod: usesPeriod}).UsesPeriod(); got != usesPeriod {
			t.Errorf("UsesPeriod() = %v, want %v", got, usesPeriod)
		}
	}
}
