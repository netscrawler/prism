package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"prism/internal/delivery/outcome"
	"prism/internal/pkg/httplib"

	"github.com/mymmrac/telego/telegoapi"
)

// HTTPCaller preserves structured Telegram API errors, including 5xx responses.
type HTTPCaller struct {
	Client *http.Client
}

// Call sends one Telegram API request.
func (h HTTPCaller) Call(
	ctx context.Context, endpoint string, data *telegoapi.RequestData,
) (*telegoapi.Response, error) {
	body := data.BodyStream
	if data.BodyRaw != nil {
		body = bytes.NewReader(data.BodyRaw)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid Telegram API request")
	}

	req.Header.Set(httplib.ContentType, data.ContentType)

	resp, err := outcome.Request(h.Client, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusBadGateway ||
		resp.StatusCode == http.StatusGatewayTimeout {
		return nil, fmt.Errorf(
			"response from Telegram gateway has HTTP status %d",
			resp.StatusCode,
		)
	}

	var reply telegoapi.Response

	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return nil, fmt.Errorf("decode Telegram API response: %w", err)
	}

	if !reply.Ok && reply.Error != nil && reply.Error.ErrorCode >= 400 {
		return &reply, nil
	}

	if !reply.Ok || resp.StatusCode < http.StatusOK ||
		resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf(
			"invalid Telegram API response (HTTP %d)",
			resp.StatusCode,
		)
	}

	// SDK обращается к полям getMe без проверки на null.
	if strings.HasSuffix(endpoint, "/getMe") {
		var me struct {
			IsBot bool `json:"is_bot"`
		}

		if json.Unmarshal(reply.Result, &me) != nil || !me.IsBot {
			return nil, errors.New("invalid Telegram bot identity")
		}
	}

	return &reply, nil
}

var _ telegoapi.Caller = HTTPCaller{}
