package common

import (
	"net/http"
	"strconv"

	"prism/internal/pkg/httplib"
)

// ReadPathVersion читает номер версии из пути и отвечает 400 при ошибке.
func ReadPathVersion(w http.ResponseWriter, r *http.Request) (int32, bool) {
	version, ok := ParseVersion(r.PathValue(PathVersion))
	if !ok {
		InvalidVersion().WriteCtx(w, r)

		return 0, false
	}

	return version, true
}

// ParseVersion разбирает положительный 32-битный номер версии.
func ParseVersion(s string) (int32, bool) {
	number, err := strconv.ParseInt(s, 10, 32)

	return int32(number), err == nil && number > 0
}

// InvalidVersion возвращает ошибку для недопустимого номера версии.
func InvalidVersion() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusBadRequest,
		"invalid_version",
		"version must be a positive 32-bit integer",
	)
}
