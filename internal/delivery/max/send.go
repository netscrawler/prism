package maxadp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"support_bot/internal/delivery/outcome"
	"support_bot/internal/pkg/retry"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	maxModel "github.com/max-messenger/max-bot-api-client-go/v2/model"
)

// sendMessage выполняет одну попытку. SDK повторяет POST при потере ответа.
func (ca *Adaptor) sendMessage(
	ctx context.Context, chatID int64, msg *maxcli.Message,
) (maxModel.SendMessageResult, error) {
	var result maxModel.SendMessageResult

	target, err := url.Parse(ca.baseURL)
	if err != nil {
		return result, retry.Permanent(fmt.Errorf("parse Max API URL: %w", err))
	}

	target.Path, target.RawPath = "/messages", ""
	target.RawQuery = url.Values{
		"chat_id": {strconv.FormatInt(chatID, 10)},
	}.Encode()

	body, err := json.Marshal(msg.MessageBody())
	if err != nil {
		return result, retry.Permanent(
			fmt.Errorf("encode Max message: %w", err),
		)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		target.String(),
		bytes.NewReader(body),
	)
	if err != nil {
		return result, retry.Permanent(
			fmt.Errorf("create Max message request: %w", err),
		)
	}

	req.Header.Set(maxcli.AuthorizationHeader, ca.token.Value())
	req.Header.Set("Content-Type", "application/json")

	resp, err := outcome.Request(ca.http, req)
	if outcome.Of(err) == outcome.Unknown {
		return result, retry.Permanent(err)
	}

	if err != nil {
		return result, err
	}

	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK ||
		resp.StatusCode >= http.StatusMultipleChoices {
		return result, classifyResponse(resp)
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return result, retry.Permanent(
			outcome.MarkUnknown(fmt.Errorf("decode Max response: %w", err)),
		)
	}

	if result.Message.Body.Mid == "" {
		err := errors.New("response from Max has no message ID")

		return result, retry.Permanent(outcome.MarkUnknown(err))
	}

	return result, nil
}

func classifyResponse(resp *http.Response) error {
	statusErr := fmt.Errorf(
		"response from Max has HTTP status %d",
		resp.StatusCode,
	)
	if resp.StatusCode == http.StatusBadGateway ||
		resp.StatusCode == http.StatusGatewayTimeout {
		return retry.Permanent(outcome.MarkUnknown(statusErr))
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		const maxRetrySeconds = 60

		seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
		if err != nil {
			return statusErr
		}

		if seconds > maxRetrySeconds {
			return retry.Permanent(statusErr)
		}

		if seconds > 0 {
			return retry.After(statusErr, time.Duration(seconds)*time.Second)
		}

		return statusErr
	}

	var reply maxcli.Error

	if err := json.NewDecoder(resp.Body).
		Decode(&reply); err == nil &&
		reply.Code != "" {
		if resp.StatusCode >= http.StatusInternalServerError ||
			reply.IsAttachmentNotReady() {
			return &reply
		}

		return retry.Permanent(&reply)
	}

	return retry.Permanent(outcome.MarkUnknown(statusErr))
}
