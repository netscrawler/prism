// Package httpcoll получает данные по HTTP.
package httpcoll

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/models"
	"support_bot/internal/pkg/retry"
	"support_bot/internal/pkg/secret"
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
	// provider возвращает именованные настройки HTTP-источников.
	provider connection.Provider
	// secrets — хранилище секретов для авторизации.
	secrets SecretGetter
	// client — клиент с повтором временных ошибок и ограничением перенаправлений.
	client *http.Client
	// log — журнал запросов сборщика.
	log *slog.Logger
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
	Timeout string `json:"timeout"`
}

// ParseHTTPURL принимает только абсолютный http(s)-URL с хостом.
func ParseHTTPURL(raw string) (*url.URL, error) {
	return connection.ParseHTTPURL(raw)
}

// New создаёт коллектор; secrets может быть nil (секреты из БД не поддерживаются).
func New(
	cfgs map[string]Config,
	secrets SecretGetter,
	log *slog.Logger,
) (*Collector, error) {
	for name, c := range cfgs {
		if err := connection.HTTP.Validate(c, nil); err != nil {
			return nil, fmt.Errorf("http source %q: %w", name, err)
		}
	}

	entries := connection.AppendEntries(nil, connection.HTTP, cfgs)

	return NewWithProvider(
		connection.NewStaticProvider(entries),
		secrets,
		log,
	), nil
}

// NewWithProvider создаёт HTTP-сборщик, читающий настройки перед каждым запросом.
func NewWithProvider(
	provider connection.Provider,
	secrets SecretGetter,
	log *slog.Logger,
) *Collector {
	return &Collector{
		provider: provider,
		secrets:  secrets,
		client: &http.Client{
			Transport:     retry.NewRoundTripper(http.DefaultTransport),
			CheckRedirect: sameHostRedirect,
		},
		log: log,
	}
}

// sameHostRedirect не идёт на другой хост: net/http при этом снимает только
// Authorization и Cookie, а секрет в auth_header ушёл бы чужому серверу.
// Смена схемы тоже запрещена: понижение https->http выдало бы секрет открытым текстом.
// Ответ 3xx тогда возвращается как есть и даёт ошибку статуса.
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	// maxRedirects — максимальное число перенаправлений одного HTTP-запроса.
	const maxRedirects = 10

	if len(via) >= maxRedirects {
		return errors.New("stopped after 10 redirects")
	}

	if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
		return http.ErrUseLastResponse
	}

	return nil
}

// parseOptions строго разбирает настройки карточки и проверяет формат, авторизацию, разделитель и тайм-аут.
func parseOptions(raw json.RawMessage) (options, time.Duration, error) {
	var o options

	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()

		if err := dec.Decode(&o); err != nil {
			return o, 0, fmt.Errorf("invalid options: %w", err)
		}
	}

	switch o.Format {
	case "", formatJSON, formatNDJSON, formatCSV,
		formatXML, formatXLSX, formatYAML, formatText:
	default:
		return o, 0, fmt.Errorf("invalid options: unknown format %q", o.Format)
	}

	if !connection.ValidHTTPAuth(o.Auth) {
		return o, 0, fmt.Errorf("invalid options: unknown auth %q", o.Auth)
	}

	if o.Delimiter != "" && utf8.RuneCountInString(o.Delimiter) != 1 {
		return o, 0, fmt.Errorf(
			"invalid options: delimiter %q must be one character",
			o.Delimiter,
		)
	}

	if o.Timeout == "" {
		return o, 0, nil
	}

	timeout, err := time.ParseDuration(o.Timeout)
	if err != nil || timeout <= 0 {
		return o, 0, fmt.Errorf("invalid options: bad timeout %q", o.Timeout)
	}

	return o, timeout, nil
}

// ValidateOptions проверяет options карточки без запроса (для валидатора отчётов).
// auth_header не обязателен: имя заголовка может прийти из конфига источника.
func ValidateOptions(raw json.RawMessage) error {
	_, _, err := parseOptions(raw)

	return err
}

// Fetch собирает строки по URL источника и параметрам запроса.
func (c *Collector) Fetch(
	ctx context.Context,
	target, query string,
	params map[string]string,
) ([]map[string]any, error) {
	return c.FetchCard(
		ctx,
		models.Card{CardUUID: target, Query: query, Params: params},
	)
}

// FetchCard собирает строки карточки и удаляет значения секретов из текста ошибки.
func (c *Collector) FetchCard(
	ctx context.Context,
	card models.Card,
) ([]map[string]any, error) {
	var secrets []secret.String

	rows, err := c.fetch(ctx, card, &secrets)

	return rows, secret.RedactError(err, secrets...)
}

// FetchSource загружает таблицу из принятого подключения или по прямому URL узла.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	opts, timeout, err := parseOptions(req.Options)
	if err != nil {
		return nil, err
	}

	cfg, u, err := sourceURL(req)
	if err != nil {
		return nil, err
	}

	var secrets []secret.String

	body, contentType, err := c.download(
		ctx,
		u,
		cfg,
		opts,
		timeout,
		req.Params,
		req.Secret,
		&secrets,
		true,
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

		u, err := namedURL(cfg, req.Connection.Name, req.Query)

		return cfg, u, err
	}

	u, err := ParseHTTPURL(req.CardUUID)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return Config{}, nil, errors.New(
			"card_uuid must be an absolute http(s) URL without userinfo",
		)
	}

	return Config{}, u, nil
}

func (c *Collector) fetch(
	ctx context.Context,
	card models.Card,
	secrets *[]secret.String,
) ([]map[string]any, error) {
	opts, optTimeout, err := parseOptions(card.Options)
	if err != nil {
		return nil, err
	}

	cfg, u, err := c.targetURL(ctx, card)
	if err != nil {
		return nil, err
	}

	body, contentType, err := c.download(
		ctx,
		u,
		cfg,
		opts,
		optTimeout,
		card.Params,
		card.Secret,
		secrets,
		false,
	)
	if err != nil {
		return nil, err
	}

	return decode(
		opts.Format,
		contentType,
		opts.Root,
		opts.Delimiter,
		opts.Sheet,
		body,
	)
}

// download выполняет GET с общей проверкой авторизации и лимитами ответа.
func (c *Collector) download(
	ctx context.Context,
	u *url.URL,
	cfg Config,
	opts options,
	optTimeout time.Duration,
	params map[string]string,
	secretName string,
	secrets *[]secret.String,
	source bool,
) ([]byte, string, error) {
	if !source || len(params) > 0 {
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

	if source && secretName != "" {
		req.Header.Del("Authorization")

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
		secrets,
	); authErr != nil {
		return nil, "", authErr
	}

	// Настройка карточки имеет приоритет над тайм-аутом источника и общим значением.
	timeout := cmp.Or(optTimeout, cfg.Timeout, defaultTimeout)

	ctx, cancel := context.WithTimeout(ctx, timeout)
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

	return body, resp.Header.Get("Content-Type"), nil
}

// targetURL ищет именованное подключение; при его отсутствии допускается прямой URL.
func (c *Collector) targetURL(
	ctx context.Context,
	card models.Card,
) (Config, *url.URL, error) {
	cfg, lookupErr := connection.GetConfig[Config](
		ctx,
		c.provider,
		connection.HTTP,
		card.CardUUID,
	)
	switch {
	case lookupErr == nil:
		u, err := namedURL(cfg, card.CardUUID, card.Query)

		return cfg, u, err

	case errors.Is(lookupErr, connection.ErrNotFound):
		u, err := ParseHTTPURL(card.CardUUID)
		if err != nil {
			return Config{}, nil, fmt.Errorf(
				"card_uuid %q is neither a configured source nor %w",
				card.CardUUID,
				err,
			)
		}

		return Config{}, u, nil

	default:
		return Config{}, nil, redactTarget(lookupErr, card.CardUUID)
	}
}

func namedURL(cfg Config, name, query string) (*url.URL, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")

	u, err := url.Parse(base + "/" + strings.TrimLeft(query, "/"))
	if err != nil {
		return nil, fmt.Errorf("source %q: invalid url: %w", name, err)
	}

	return u, nil
}

// redactTarget скрывает чувствительные части прямого URL в сообщении провайдера.
func redactTarget(err error, target string) error {
	u, parseErr := ParseHTTPURL(target)
	if parseErr != nil {
		return err
	}

	values := []secret.String{
		secret.String(strconv.Quote(target)),
		secret.String(target),
		secret.String(u.RawQuery),
	}
	if password, ok := u.User.Password(); ok {
		values = append(values, secret.String(password))
	}

	for _, params := range u.Query() {
		for _, value := range params {
			values = append(values, secret.String(value))
		}
	}

	return secret.RedactError(err, values...)
}

// authorize выставляет авторизацию: секрет карточки перекрывает конфиг источника.
func (c *Collector) authorize(
	ctx context.Context,
	req *http.Request,
	u *url.URL,
	cfg Config,
	opts options,
	secretName string,
	secrets *[]secret.String,
) error {
	mode := cmp.Or(opts.Auth, cfg.Auth)
	hdr := cmp.Or(opts.AuthHeader, cfg.AuthHeader)
	value := cfg.Token.Value()
	user, pass := cfg.User, cfg.Password.Value()

	*secrets = append(*secrets, cfg.Token, cfg.Password)

	if secretName != "" {
		if c.secrets == nil {
			return fmt.Errorf(
				"%w: secret %q: secrets are not supported",
				collector.ErrSourceSecretUnavailable,
				secretName,
			)
		}

		v, host, err := c.secrets.Get(ctx, secretName)
		if err != nil {
			return fmt.Errorf(
				"%w: secret %q: %w",
				collector.ErrSourceSecretUnavailable,
				secretName,
				err,
			)
		}

		// Секрет уходит только на свой хост: "host:port" сравнивается с портом,
		// "host" (в том числе IPv6 без скобок) — с любым портом.
		if !strings.EqualFold(host, u.Host) &&
			!strings.EqualFold(host, u.Hostname()) {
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
		req.Header.Set("Authorization", "Bearer "+value)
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
