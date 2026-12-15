package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"support_bot/internal/connection"
	"support_bot/internal/deps"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/idna"
)

// ErrInvalidSecretHost означает, что адресат секрета не задан как hostname[:port].
var ErrInvalidSecretHost = errors.New(
	"secret host must be a hostname or hostname:port",
)

var secretHostnameProfile = idna.New(
	idna.MapForLookup(),
	idna.VerifyDNSLength(true),
)

// NormalizeSecretHost проверяет синтаксис адресата, не выполняя DNS-запросов.
func NormalizeSecretHost(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" || strings.ContainsAny(host, "/\\@?#%") {
		return "", ErrInvalidSecretHost
	}

	// Хост IPv6 без порта совпадает с URL.Hostname(), у которого нет скобок.
	bare := host
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		bare = host[1 : len(host)-1]
	}

	if addr, err := netip.ParseAddr(bare); err == nil && addr.Is6() {
		return bare, nil
	}

	name, port, splitErr := net.SplitHostPort(host)
	if splitErr != nil {
		if strings.Contains(host, ":") {
			return "", ErrInvalidSecretHost
		}

		name = host
	} else if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
		return "", ErrInvalidSecretHost
	}

	if strings.HasPrefix(host, "[") {
		if addr, err := netip.ParseAddr(name); err != nil || !addr.Is6() {
			return "", ErrInvalidSecretHost
		}

		return host, nil
	}

	ascii, err := secretHostnameProfile.ToASCII(name)
	if err != nil || ascii == "" || ascii == "." {
		return "", ErrInvalidSecretHost
	}

	return host, nil
}

// CheckSecretHostChange возвращает узлы, которым новый хост запрещает использовать секрет.
func CheckSecretHostChange(
	ctx context.Context,
	provider connection.Provider,
	oldHost string,
	newHost string,
	usage []deps.SecretUsage,
) ([]deps.SecretUsage, error) {
	if oldHost == newHost {
		return nil, nil
	}

	var incompatible []deps.SecretUsage

	for _, use := range usage {
		raw, err := secretUsageURL(ctx, provider, use)
		if err != nil {
			return nil, err
		}

		u, err := connection.ParseHTTPURL(raw)
		if err != nil || u.Hostname() == "" || u.User != nil ||
			!secret.HostMatches(newHost, u) {
			incompatible = append(incompatible, use)
		}
	}

	return incompatible, nil
}

func secretUsageURL(
	ctx context.Context,
	provider connection.Provider,
	use deps.SecretUsage,
) (string, error) {
	if _, name := deps.NodeConnection(use.Node); name != "" {
		cfg, err := connection.GetConfig[connection.HTTPConfig](
			ctx,
			provider,
			connection.HTTP,
			name,
		)
		if errors.Is(err, connection.ErrNotFound) ||
			errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}

		if err != nil {
			return "", fmt.Errorf(
				"read HTTP connection for secret usage: %w",
				err,
			)
		}

		return cfg.BaseURL, nil
	}

	var props struct {
		CardUUID string `json:"card_uuid"`
	}

	if err := json.Unmarshal(use.Node.Properties, &props); err != nil {
		return "", fmt.Errorf(
			"decode HTTP properties for secret usage: %w",
			err,
		)
	}

	return props.CardUUID, nil
}
