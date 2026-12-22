package httplib

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
)

// WriteDashboard потоково отдаёт HTML в песочнице с разрешёнными по хешам скриптами.
func WriteDashboard(
	w http.ResponseWriter,
	html io.Reader,
	hashes []string,
) error {
	const prefix = "sha256-"

	sources := make([]string, 0, len(hashes))
	for _, hash := range hashes {
		digest, ok := strings.CutPrefix(hash, prefix)
		if !ok || len(digest) != base64.StdEncoding.EncodedLen(sha256.Size) {
			continue
		}

		decoded, err := base64.StdEncoding.Strict().DecodeString(digest)
		if err == nil && len(decoded) == sha256.Size {
			sources = append(sources, "'"+hash+"'")
		}
	}

	if len(sources) == 0 {
		sources = append(sources, "'none'")
	}

	headers := w.Header()
	headers.Set(ContentType, "text/html")
	headers.Set(ContentDisposition, "inline")
	headers.Set(XContentTypeOptions, "nosniff")
	headers.Set(CacheControl, "no-store")

	policy := "sandbox allow-scripts; default-src 'none'; script-src " +
		strings.Join(
			sources,
			" ",
		) + "; style-src 'unsafe-inline'; img-src data:; " +
		"font-src data:; frame-ancestors 'self'"
	headers.Set(ContentSecurityPolicy, policy)

	_, err := io.Copy(w, html)

	return err
}
