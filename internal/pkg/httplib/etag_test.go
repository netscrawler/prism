package httplib

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestETag проверяет формат сильной метки версии ресурса.
func TestETag(t *testing.T) {
	if got := ETag("report", "7", 3); got != `"report:7:3"` {
		t.Fatalf("got %s", got)
	}
}

// TestParseIfMatch проверяет разбор и отклонение неверных заголовков If-Match.
func TestParseIfMatch(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// headers — значения заголовка If-Match.
		headers []string
		// typ — тип ресурса в ETag.
		typ string
		// id — идентификатор ресурса в ETag.
		id string
		// rev — ожидаемая версия ресурса.
		rev int64
		// code — ожидаемый код состояния HTTP.
		code int
		// kind — ожидаемый машинный код ошибки.
		kind string
	}{
		{"valid", []string{`"report:1:2"`}, "report", "1", 2, 0, ""},
		{"colon in id", []string{`"chat:a:b:5"`}, "chat", "a:b", 5, 0, ""},
		{"missing", nil, "report", "1", 0, 428, "if_match_required"},
		{"empty", []string{""}, "report", "1", 0, 428, "if_match_required"},
		{"star", []string{`*`}, "report", "1", 0, 400, "invalid_if_match"},
		{
			"weak",
			[]string{`W/"report:1:2"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"list",
			[]string{`"report:1:2", "report:1:3"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"two headers",
			[]string{`"report:1:2"`, `"report:1:3"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"unquoted",
			[]string{`report:1:2`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"other type",
			[]string{`"chat:1:2"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"other id",
			[]string{`"report:2:2"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"rev zero",
			[]string{`"report:1:0"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
		{
			"rev nan",
			[]string{`"report:1:abc"`},
			"report",
			"1",
			0,
			400,
			"invalid_if_match",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPut, "/", http.NoBody)
			for _, h := range tt.headers {
				r.Header.Add(IfMatch, h)
			}

			rev, herr := ParseIfMatch(r, tt.typ, tt.id)
			if tt.code == 0 {
				if herr != nil || rev != tt.rev {
					t.Fatalf("got rev=%d err=%v, want %d", rev, herr, tt.rev)
				}

				return
			}

			if herr == nil || herr.Code != tt.code || herr.Kind != tt.kind {
				t.Fatalf("got %+v, want %d %s", herr, tt.code, tt.kind)
			}
		})
	}
}

// TestVersionConflict_WriteCtx проверяет ответ о конфликте версий с текущей меткой ресурса.
func TestVersionConflict_WriteCtx(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/", http.NoBody)

	req = req.WithContext(WithRequestID(req.Context(), "rid-1"))

	rec := httptest.NewRecorder()

	VersionConflict("report", "1", 4).WriteCtx(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("got status %d", rec.Code)
	}

	var body map[string]any

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if body["error"] != "version_conflict" || body["revision"] != float64(4) ||
		body["request_id"] != "rid-1" || body["etag"] != `"report:1:4"` {
		t.Fatalf("unexpected body %v", body)
	}

	if h := rec.Header().Get(HeaderETag); h != body["etag"] {
		t.Fatalf("header ETag %q != body etag %v", h, body["etag"])
	}
}
