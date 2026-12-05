package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	defaultAPIBase   = "https://api.telegram.org"
	maxReplyBytes    = 4 << 20
	requestTimeout   = 10 * time.Second
	conflictHTTPCode = http.StatusConflict
	textField        = "text"
)

// APIError is a Bot API call Telegram answered with ok: false. Its message
// never carries the request URL, which holds the bot token.
type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Method, e.Code, e.Description)
}

type botAPI struct {
	base   string
	token  string
	client *http.Client
}

type apiReply struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (b *botAPI) call(ctx context.Context, method string, request, result any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("%s: encode request: %w", method, err)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+"/bot"+b.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: build request: %w", method, withoutURL(err))
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("User-Agent", "Faultline-Telegram")
	response, err := b.client.Do(httpRequest)
	if err != nil {
		return fmt.Errorf("%s: %w", method, withoutURL(err))
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes))
	closeErr := response.Body.Close()
	if err != nil {
		return fmt.Errorf("%s: read reply: %w", method, withoutURL(err))
	}
	if closeErr != nil {
		return fmt.Errorf("%s: close reply: %w", method, withoutURL(closeErr))
	}
	var reply apiReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return &APIError{Method: method, Code: response.StatusCode, Description: "unreadable reply"}
	}
	if !reply.OK {
		return &APIError{
			Method: method, Code: response.StatusCode, Description: truncate(reply.Description, 300),
			RetryAfter: time.Duration(reply.Parameters.RetryAfter) * time.Second,
		}
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(reply.Result, result); err != nil {
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

// withoutURL strips the *url.Error wrapper, whose message repeats the
// request URL and so the bot token.
func withoutURL(err error) error {
	if urlError, ok := errors.AsType[*url.Error](err); ok {
		return urlError.Err
	}
	return err
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Message keeps entities as received so an edit can send them back
// unchanged.
type Message struct {
	MessageID int64             `json:"message_id"`
	Date      int64             `json:"date"`
	Chat      Chat              `json:"chat"`
	From      *User             `json:"from"`
	Text      string            `json:"text"`
	Entities  []json.RawMessage `json:"entities"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

func (b *botAPI) getMe(ctx context.Context) (User, error) {
	var me User
	err := b.call(ctx, "getMe", struct{}{}, &me)
	return me, err
}

func (b *botAPI) getUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]Update, error) {
	var updates []Update
	err := b.call(ctx, "getUpdates", map[string]any{
		"offset":          offset,
		"timeout":         int(timeout / time.Second),
		"allowed_updates": []string{"message", "callback_query"},
	}, &updates)
	return updates, err
}

func (b *botAPI) sendMessage(ctx context.Context, chatID int64, text string) error {
	return b.call(ctx, "sendMessage", map[string]any{
		"chat_id": chatID, textField: text, "link_preview_options": map[string]bool{"is_disabled": true},
	}, nil)
}

func (b *botAPI) answerCallbackQuery(ctx context.Context, id, text string, alert bool) error {
	return b.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, textField: text, "show_alert": alert}, nil)
}

func (b *botAPI) editMessageText(ctx context.Context, chatID, messageID int64, text string, entities []json.RawMessage, markup any) error {
	request := map[string]any{
		"chat_id": chatID, "message_id": messageID, textField: text,
		"reply_markup": markup, "link_preview_options": map[string]bool{"is_disabled": true},
	}
	if len(entities) > 0 {
		request["entities"] = entities
	}
	return b.call(ctx, "editMessageText", request, nil)
}
