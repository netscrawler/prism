package connection

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CheckError содержит безопасный машинный код проверки подключения.
type CheckError string

// Коды проверки не зависят от сообщения удалённого источника.
const (
	ErrCheckTimeout          CheckError = "timeout"
	ErrCheckDNSFailed        CheckError = "dns_failed"
	ErrCheckConnectFailed    CheckError = "connect_failed"
	ErrCheckTLSFailed        CheckError = "tls_failed"
	ErrCheckAuthFailed       CheckError = "auth_failed"
	ErrCheckRedirectRejected CheckError = "redirect_rejected"
	ErrCheckBadResponse      CheckError = "bad_response"

	// AppMetricaApplicationsURL используется для чтения списка приложений.
	AppMetricaApplicationsURL = "https://api.appmetrica.yandex.ru/management/v1/applications"
)

// Error возвращает фиксированное безопасное описание результата проверки.
func (e CheckError) Error() string {
	switch e {
	case ErrCheckTimeout:
		return "Connection check timed out"
	case ErrCheckDNSFailed:
		return "Source hostname could not be resolved"
	case ErrCheckConnectFailed:
		return "Could not reach the source"
	case ErrCheckTLSFailed:
		return "TLS handshake or certificate verification failed"
	case ErrCheckAuthFailed:
		return "Source rejected authentication or access"
	case ErrCheckRedirectRejected:
		return "Source redirect was rejected"
	default:
		return "Unexpected source response"
	}
}

// Test проверяет источник за 10 секунд и возвращает только безопасную ошибку.
// Для Prometheus через Grafana provider разрешает ссылку на подключение Grafana.
func (kind Kind) Test(ctx context.Context, cfg any, provider Provider) error {
	// Ретраи сборщиков ждут 15 секунд и превращают сбой транспорта в таймаут проверки.
	client := &http.Client{CheckRedirect: httplib.SameHostRedirect}

	return kind.test(ctx, cfg, provider, client)
}

func (kind Kind) test(
	ctx context.Context,
	cfg any,
	provider Provider,
	client *http.Client,
) error {
	if cfg == nil || kind.ConfigType() != reflect.TypeOf(cfg) {
		return ErrCheckBadResponse
	}

	const checkTimeout = 10 * time.Second

	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	switch c := cfg.(type) {
	case PostgresConfig:
		return checkPostgres(ctx, c)
	case HTTPConfig:
		return checkNamedHTTP(ctx, client, c)
	case PrometheusConfig:
		return checkPrometheus(ctx, client, c, provider)
	case GrafanaConfig:
		auth := bearerCheckAuth(c.Token)
		if err := checkGET(ctx, client, c.URL, "api/health", auth); err != nil {
			return err
		}

		return checkGET(ctx, client, c.URL, "api/user", auth)

	case ZabbixConfig:
		return checkZabbix(ctx, client, c)
	case JiraConfig:
		return checkGET(
			ctx,
			client,
			c.JiraHost,
			"rest/api/2/myself",
			bearerCheckAuth(c.AuthToken),
		)

	case AppMetricaConfig:
		return checkGET(
			ctx,
			client,
			AppMetricaApplicationsURL,
			"",
			func(req *http.Request) {
				req.Header.Set(
					httplib.Authorization,
					"OAuth "+c.OAuthToken.Value(),
				)
			},
		)

	case MetabaseConfig:
		return checkGET(ctx, client, c.Domain, "api/health", nil)
	default:
		return ErrCheckBadResponse
	}
}

func checkPostgres(ctx context.Context, cfg PostgresConfig) error {
	if cfg.DSN == "" {
		return ErrCheckBadResponse
	}

	conn, err := pgx.Connect(ctx, cfg.DSN.Value())
	if err != nil {
		return checkTransportError(err)
	}

	defer conn.Close(ctx)

	_, err = conn.Exec(ctx, "SELECT 1")

	return checkTransportError(err)
}

func checkPrometheus(
	ctx context.Context,
	client *http.Client,
	cfg PrometheusConfig,
	provider Provider,
) error {
	const buildInfo = "api/v1/status/buildinfo"

	if cfg.Grafana != "" {
		if provider == nil || cfg.DatasourceUID == "" {
			return ErrCheckBadResponse
		}

		grafana, err := GetConfig[GrafanaConfig](
			ctx,
			provider,
			Grafana,
			cfg.Grafana,
		)
		if err != nil {
			return checkTransportError(err)
		}

		endpoint := "api/datasources/proxy/uid/" + url.PathEscape(
			cfg.DatasourceUID,
		) + "/" + buildInfo

		return checkGET(
			ctx,
			client,
			grafana.URL,
			endpoint,
			bearerCheckAuth(grafana.Token),
		)
	}

	var auth func(*http.Request)

	switch {
	case cfg.BearerToken != "":
		auth = bearerCheckAuth(cfg.BearerToken)
	case cfg.BasicAuth != nil:
		auth = func(req *http.Request) { req.SetBasicAuth(cfg.BasicAuth.User, cfg.BasicAuth.Password.Value()) }
	}

	return checkGET(ctx, client, cfg.URL, buildInfo, auth)
}

func bearerCheckAuth(token secret.String) func(*http.Request) {
	return func(req *http.Request) { req.Header.Set(httplib.Authorization, "Bearer "+token.Value()) }
}

func checkTransportError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return ErrCheckTimeout
	}

	if errors.Is(err, httplib.ErrTooManyRedirects) {
		return ErrCheckRedirectRejected
	}

	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return ErrCheckTimeout
	}

	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return ErrCheckDNSFailed
	}

	if isCheckTLSError(err) {
		return ErrCheckTLSFailed
	}

	if pgErr, ok := errors.AsType[*pgconn.PgError](
		err,
	); ok &&
		strings.HasPrefix(pgErr.Code, "28") {
		return ErrCheckAuthFailed
	}

	if _, ok := errors.AsType[*net.OpError](err); ok || errors.Is(err, io.EOF) {
		return ErrCheckConnectFailed
	}

	return ErrCheckBadResponse
}

func isCheckTLSError(err error) bool {
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}

	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return true
	}

	_, ok := errors.AsType[tls.AlertError](err)

	return ok
}
