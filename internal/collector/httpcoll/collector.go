// Package httpcoll получает данные по HTTP.
package httpcoll

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/retry"
	"prism/internal/pkg/secret"
)

// Настройки HTTP-сборщика задают ограничения ответа и поддерживаемые способы авторизации.
const (
	// defaultTimeout — тайм-аут запроса при отсутствии настройки источника или карточки.
	defaultTimeout = 30 * time.Second
	// errBodyLimit — максимальная длина тела ответа, включаемая в сообщение об ошибке.
	errBodyLimit = 512

	// authBearer — авторизация токеном в заголовке Authorization.
	authBearer = "bearer"
	// authBasic — авторизация именем пользователя и паролем.
	authBasic = "basic"
	// authHeader — авторизация токеном в указанном заголовке.
	authHeader = "header"
)

// maxBody — переменная, чтобы тест мог её занизить.
var maxBody int64 = 50 << 20

// SecretGetter отдаёт расшифрованное значение секрета из БД и хост, к которому он привязан.
type SecretGetter interface {
	// Get возвращает значение секрета и имя хоста, на который его разрешено отправить.
	Get(ctx context.Context, name string) (value, host string, err error)
}

// Collector хранит источники и HTTP-клиент для получения данных отчёта.
type Collector struct {
	// secrets — хранилище секретов для авторизации.
	secrets SecretGetter
	// client — клиент с повтором временных ошибок и ограничением перенаправлений.
	client *http.Client
}

// options — колонка options запроса.
type options struct {
	// Headers — дополнительные заголовки запроса.
	Headers map[string]string `json:"headers"`
	// Format — формат тела ответа.
	Format string `json:"format"`
	// Root — путь к нужному значению в ответе.
	Root string `json:"root"`
	// Delimiter — разделитель полей CSV.
	Delimiter string `json:"delimiter"`
	// Sheet — имя листа XLSX.
	Sheet string `json:"sheet"`
	// Auth — способ авторизации.
	Auth string `json:"auth"`
	// AuthHeader — имя заголовка для авторизации токеном.
	AuthHeader string `json:"auth_header"`
	// Timeout — тайм-аут HTTP-запроса.
	Timeout  string `json:"timeout"`
	duration time.Duration
}

// New создаёт HTTP-сборщик для запросов графа.
func New(secrets SecretGetter) *Collector {
	return NewWithClient(&http.Client{
		Transport:     retry.NewRoundTripper(http.DefaultTransport),
		CheckRedirect: httplib.SameHostRedirect,
	}, secrets)
}

// NewWithClient использует переданную политику перенаправлений.
func NewWithClient(client *http.Client, secrets SecretGetter) *Collector {
	return &Collector{client: client, secrets: secrets}
}

// parseOptions строго разбирает настройки узла и проверяет формат, авторизацию, разделитель и тайм-аут.
func parseOptions(raw json.RawMessage) (options, string, error) {
	var o options

	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()

		if err := dec.Decode(&o); err != nil {
			return o, "", fmt.Errorf("invalid options: %w", err)
		}
	}

	switch o.Format {
	case "", formatJSON, formatNDJSON, formatCSV,
		formatXML, formatXLSX, formatYAML, formatText:
	default:
		return o, "/format", fmt.Errorf(
			"invalid options: unknown format %q",
			o.Format,
		)
	}

	if !connection.ValidHTTPAuth(o.Auth) {
		return o, "/auth", fmt.Errorf(
			"invalid options: unknown auth %q",
			o.Auth,
		)
	}

	if o.Delimiter != "" && utf8.RuneCountInString(o.Delimiter) != 1 {
		return o, "/delimiter", fmt.Errorf(
			"invalid options: delimiter %q must be one character",
			o.Delimiter,
		)
	}

	if key := connection.DuplicateHTTPHeader(o.Headers); key != "" {
		path := jsontext.Pointer("/headers").AppendToken(key)

		return o, string(path), errors.New("duplicate HTTP header")
	}

	if o.Timeout != "" {
		timeout, err := time.ParseDuration(o.Timeout)
		if err != nil || timeout <= 0 {
			return o, "/timeout", fmt.Errorf(
				"invalid options: bad timeout %q",
				o.Timeout,
			)
		}

		o.duration = timeout
	}

	return o, "", nil
}

func (o options) requestTimeout(configured time.Duration) time.Duration {
	return cmp.Or(o.duration, configured, defaultTimeout)
}

// ValidateOptions возвращает путь к ошибочному полю относительно options и причину отказа.
func ValidateOptions(raw json.RawMessage) (string, error) {
	_, path, err := parseOptions(raw)

	return path, err
}

// FetchSource загружает таблицу из принятого подключения или по прямому URL узла.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	opts, _, err := parseOptions(req.Options)
	if err != nil {
		return nil, err
	}

	cfg, u, err := sourceURL(req)
	if err != nil {
		return nil, err
	}

	if req.Secret == "" && req.Connection.HTTPSecretName != "" {
		req.Secret = req.Connection.HTTPSecretName
		opts.Auth = cmp.Or(opts.Auth, cfg.Auth)
	}

	var secrets []secret.String

	body, contentType, err := c.download(
		ctx,
		u,
		cfg,
		opts,
		req.Params,
		req.Secret,
		req.BoundSecret,
		&secrets,
	)
	if err != nil {
		return nil, secret.RedactError(err, secrets...)
	}

	result, err := decodeTable(opts, contentType, body)

	return result, secret.RedactError(err, secrets...)
}

func sourceURL(req collector.SourceRequest) (Config, *url.URL, error) {
	if req.Connection.Kind != "" || req.Connection.Name != "" {
		cfg, err := collector.SourceConfig[Config](
			req.Connection,
			connection.HTTP,
		)
		if err != nil {
			return Config{}, nil, err
		}

		if connection.DuplicateHTTPHeader(cfg.Headers) != "" {
			return Config{}, nil, errors.New(
				"duplicate HTTP header in connection",
			)
		}

		u, err := namedURL(cfg, req.Connection.Name, req.Query)

		return cfg, u, err
	}

	u, err := connection.ParseHTTPURL(req.CardUUID)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return Config{}, nil, errors.New(
			"card_uuid must be an absolute http(s) URL without userinfo",
		)
	}

	return Config{}, u, nil
}

// download выполняет GET с общей проверкой авторизации и лимитами ответа.
func (c *Collector) download(
	ctx context.Context,
	u *url.URL,
	cfg Config,
	opts options,
	params map[string]string,
	secretName string,
	boundSecret *collector.SourceSecret,
	secrets *[]secret.String,
) ([]byte, string, error) {
	if len(params) > 0 {
		q := u.Query()
		for k, v := range params {
			q.Set(k, v)
		}

		u.RawQuery = q.Encode()
	}

	// В ошибки идёт только scheme+host+path: в query может быть ключ API.
	safeURL := u.Scheme + "://" + u.Host + u.Path

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		u.String(),
		http.NoBody,
	)
	if err != nil {
		return nil, "", fmt.Errorf("build request %s: %w", safeURL, err)
	}

	for _, h := range []map[string]string{cfg.Headers, opts.Headers} {
		for k, v := range h {
			req.Header.Set(k, v)
		}
	}

	if secretName != "" {
		req.Header.Del(httplib.Authorization)

		if cfg.Auth == authHeader {
			req.Header.Del(cfg.AuthHeader)
		}
	}

	if authErr := c.authorize(
		ctx,
		req,
		u,
		cfg,
		opts,
		secretName,
		boundSecret,
		secrets,
	); authErr != nil {
		return nil, "", authErr
	}

	// Настройка узла имеет приоритет над тайм-аутом источника и общим значением.
	ctx, cancel := context.WithTimeout(ctx, opts.requestTimeout(cfg.Timeout))
	defer cancel()

	resp, err := c.client.Do(req.WithContext(ctx))
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}

		return nil, "", fmt.Errorf("http get %s: %w", safeURL, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, "", fmt.Errorf("read response %s: %w", safeURL, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if int64(len(body)) > maxBody {
			// Прочитанный префикс может оканчиваться частью секрета.
			return nil, "", fmt.Errorf(
				"http %s: status %d",
				safeURL,
				resp.StatusCode,
			)
		}

		safeBody := secret.RedactValues(string(body), *secrets...)

		return nil, "", fmt.Errorf(
			"http %s: status %d: %s",
			safeURL,
			resp.StatusCode,
			safeBody[:min(len(safeBody), errBodyLimit)],
		)
	}

	if int64(len(body)) > maxBody {
		return nil, "", errors.New("response body exceeds 50 MB")
	}

	return body, resp.Header.Get(httplib.ContentType), nil
}

func namedURL(cfg Config, name, query string) (*url.URL, error) {
	base, _, _ := strings.Cut(cfg.BaseURL, "#")
	base, defaults, _ := strings.Cut(base, "?")

	base = strings.TrimRight(base, "/")

	u, err := url.Parse(base + "/" + strings.TrimLeft(query, "/"))
	if err != nil {
		return nil, fmt.Errorf("source %q: invalid url: %w", name, err)
	}

	if defaults != "" {
		if u.RawQuery != "" {
			defaults += "&"
		}

		u.RawQuery = defaults + u.RawQuery
	}

	return u, nil
}

// authorize выставляет авторизацию: секрет узла перекрывает конфиг источника.
func (c *Collector) authorize(
	ctx context.Context,
	req *http.Request,
	u *url.URL,
	cfg Config,
	opts options,
	secretName string,
	boundSecret *collector.SourceSecret,
	secrets *[]secret.String,
) error {
	mode := cmp.Or(opts.Auth, cfg.Auth)
	hdr := cmp.Or(opts.AuthHeader, cfg.AuthHeader)
	value := cfg.Token.Value()
	user, pass := cfg.User, cfg.Password.Value()

	*secrets = append(*secrets, cfg.Token, cfg.Password)

	if secretName != "" {
		v, host, err := c.sourceSecret(ctx, secretName, boundSecret)
		if err != nil {
			return fmt.Errorf(
				"%w: secret %q: %w",
				collector.ErrSourceSecretUnavailable,
				secretName,
				err,
			)
		}

		if !secret.HostMatches(host, u) {
			return fmt.Errorf(
				"secret %q is bound to host %q, request host %q",
				secretName, host, u.Host,
			)
		}

		*secrets = append(*secrets, secret.String(v))
		mode, value = cmp.Or(opts.Auth, authBearer), v
	}

	switch mode {
	case authBearer:
		req.Header.Set(httplib.Authorization, "Bearer "+value)
	case authBasic:
		if secretName != "" { // секрет basic — "user:password"
			var ok bool

			if user, pass, ok = strings.Cut(value, ":"); !ok {
				return fmt.Errorf(
					"secret %q: basic auth value must be user:password",
					secretName,
				)
			}

			*secrets = append(*secrets, secret.String(pass))
		}

		req.SetBasicAuth(user, pass)

		*secrets = append(
			*secrets,
			secret.BasicAuthCredential(user, secret.String(pass)),
		)

	case authHeader:
		if hdr == "" {
			return errors.New("auth_header is not set")
		}

		req.Header.Set(hdr, value)
	}

	return nil
}

func (c *Collector) sourceSecret(
	ctx context.Context,
	name string,
	bound *collector.SourceSecret,
) (value, host string, err error) {
	switch {
	case bound != nil:
		return bound.Value.Value(), bound.Host, nil
	case c.secrets == nil:
		return "", "", errors.New("secrets are not supported")
	default:
		return c.secrets.Get(ctx, name)
	}
}
