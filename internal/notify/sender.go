package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	defaultTelegramAPI = "https://api.telegram.org"
	sendTimeout        = 10 * time.Second
	// maxResponseBytes bounds how much of a destination's reply is read; only
	// Telegram's short JSON error description is ever used.
	maxResponseBytes = 64 << 10
	maxErrorRunes    = 300
	userAgent        = "Faultline-Notifications"
)

// SendError is a failed delivery. Its message never contains the
// destination URL: a Telegram URL carries the bot token in its path, and a
// webhook URL may carry credentials, while this message is stored and shown
// in the dashboard.
type SendError struct {
	Message string
	// Permanent marks a rejection retrying cannot fix (a bad token, an
	// unknown chat, a 404 endpoint).
	Permanent bool
	// RetryAfter is the destination's own back-off request, zero if none.
	RetryAfter time.Duration
}

func (e *SendError) Error() string { return e.Message }

type SenderOptions struct {
	// Network is what webhooks and Telegram proxies may reach beyond public
	// addresses; see netguard.Policy.Allows.
	Network netguard.Policy
	// Client replaces both the Telegram and the guarded webhook client. Only
	// tests set it, to reach an httptest server on loopback.
	Client *http.Client
	// TelegramAPI overrides https://api.telegram.org, for tests.
	TelegramAPI string
	// Buttons signs the Resolve and Ignore buttons of channels that have
	// them; nil sends every message without buttons.
	Buttons *CallbackSigner
	Now     func() time.Time
}

type Sender struct {
	telegramClient *http.Client
	webhookClient  *http.Client
	proxyTransport func() *http.Transport
	telegramAPI    string
	buttons        *CallbackSigner
	now            func() time.Time
}

func NewSender(options SenderOptions) *Sender {
	sender := &Sender{
		telegramClient: options.Client,
		webhookClient:  options.Client,
		proxyTransport: func() *http.Transport { return netguard.Transport(options.Network) },
		telegramAPI:    options.TelegramAPI,
		buttons:        options.Buttons,
		now:            options.Now,
	}
	if options.Client == nil {
		sender.telegramClient = netguard.NewClient(http.DefaultTransport, sendTimeout)
		sender.webhookClient = netguard.NewClient(netguard.Transport(options.Network), sendTimeout)
	}
	if sender.telegramAPI == "" {
		sender.telegramAPI = defaultTelegramAPI
	}
	if sender.now == nil {
		sender.now = time.Now
	}
	return sender
}

// Reply is what the destination answered: its HTTP status and the start of
// its body. Both are zero when no answer arrived.
type Reply struct {
	Status int
	Body   []byte
}

// Send delivers n to destination and returns the destination's reply, also
// on failure. deliveryID identifies the attempt to a webhook receiver so it
// can drop a redelivery it already processed.
func (s *Sender) Send(ctx context.Context, destination Destination, n Notification, deliveryID int64) (Reply, error) {
	switch destination.Kind {
	case KindTelegram:
		return s.sendTelegram(ctx, destination, n)
	case KindWebhook:
		return s.sendWebhook(ctx, destination, n, deliveryID)
	case KindSlack, KindDiscord, KindTeams, KindGoogleChat, KindNtfy, KindGotify, KindZulip:
		return s.sendPreset(ctx, destination, n, presetRequests[destination.Kind])
	}
	return Reply{}, &SendError{Message: fmt.Sprintf("unknown channel kind %q", destination.Kind), Permanent: true}
}

var presetRequests = map[Kind]func(Destination, Notification) (outgoing, error){
	KindSlack:      slackRequest,
	KindDiscord:    discordRequest,
	KindTeams:      teamsRequest,
	KindGoogleChat: googleChatRequest,
	KindNtfy:       ntfyRequest,
	KindGotify:     gotifyRequest,
	KindZulip:      zulipRequest,
}

// sendPreset adds the service's own reason to a refusal: a Test that fails
// with "zulip: HTTP 400: Stream 'x' does not exist" can be fixed without
// guessing.
func (s *Sender) sendPreset(ctx context.Context, destination Destination, n Notification, build func(Destination, Notification) (outgoing, error)) (Reply, error) {
	prefix := string(destination.Kind)
	request, err := build(destination, n)
	if err != nil {
		return Reply{}, &SendError{Message: prefix + ": encode message: " + err.Error(), Permanent: true}
	}
	status, header, body, err := s.post(ctx, s.webhookClient, request)
	if err != nil {
		return Reply{}, transportError(prefix, destination, err)
	}
	reply := Reply{Status: status, Body: body}
	if status >= 200 && status < 300 {
		return reply, nil
	}
	message := fmt.Sprintf("%s: HTTP %d", prefix, status)
	if reason := describeReply(body, destination); reason != "" {
		message += ": " + reason
	}
	return reply, &SendError{Message: message, Permanent: !retryableStatus(status), RetryAfter: retryAfterHeader(header)}
}

type telegramRequest struct {
	ChatID             string                 `json:"chat_id"`
	Text               string                 `json:"text"`
	ParseMode          string                 `json:"parse_mode"`
	LinkPreviewOptions telegramPreviewOptions `json:"link_preview_options"`
	ReplyMarkup        *InlineKeyboard        `json:"reply_markup,omitempty"`
}

type telegramPreviewOptions struct {
	IsDisabled bool `json:"is_disabled"`
}

type telegramResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (s *Sender) sendTelegram(ctx context.Context, destination Destination, n Notification) (Reply, error) {
	if destination.Secret == "" {
		return Reply{}, &SendError{Message: "telegram: no bot token is configured", Permanent: true}
	}
	body, err := json.Marshal(telegramRequest{
		ChatID:             destination.Target,
		Text:               TelegramText(n),
		ParseMode:          "HTML",
		LinkPreviewOptions: telegramPreviewOptions{IsDisabled: true},
		ReplyMarkup:        s.issueKeyboard(destination, n),
	})
	if err != nil {
		return Reply{}, &SendError{Message: "telegram: encode message: " + err.Error(), Permanent: true}
	}
	client, err := s.telegramClientFor(destination.Proxy)
	if err != nil {
		return Reply{}, err
	}
	endpoint := s.telegramAPI + "/bot" + destination.Secret + "/sendMessage"
	status, header, answer, err := s.post(ctx, client, outgoing{url: endpoint, body: body, contentType: contentTypeJSON})
	if err != nil {
		return Reply{}, transportError("telegram", destination, err)
	}
	reply := Reply{Status: status, Body: answer}
	var parsed telegramResponse
	_ = json.Unmarshal(answer, &parsed)
	if status >= 200 && status < 300 && parsed.OK {
		return reply, nil
	}
	message := fmt.Sprintf("telegram: HTTP %d", status)
	if parsed.Description != "" {
		message += ": " + truncate(blankSecrets(parsed.Description, destination), maxErrorRunes)
	}
	retryAfter := time.Duration(parsed.Parameters.RetryAfter) * time.Second
	if retryAfter == 0 {
		retryAfter = retryAfterHeader(header)
	}
	return reply, &SendError{Message: message, Permanent: !retryableStatus(status), RetryAfter: retryAfter}
}

// issueKeyboard returns the buttons for a message about an issue: Resolve
// and Ignore for one that is open, Unresolve for one just resolved or
// ignored. A test message, a new release and a channel without buttons get
// none.
func (s *Sender) issueKeyboard(destination Destination, n Notification) *InlineKeyboard {
	if !destination.TelegramButtons || s.buttons == nil || n.IssueID <= 0 || n.Trigger == TriggerTest || n.Trigger == TriggerRelease {
		return nil
	}
	botID, ok := BotID(destination.Secret)
	if !ok {
		return nil
	}
	open := n.Trigger != TriggerResolved && n.Trigger != TriggerIgnored
	keyboard := s.buttons.IssueKeyboard(botID, n.IssueID, open)
	return &keyboard
}

func (s *Sender) telegramClientFor(proxy string) (*http.Client, error) {
	if proxy == "" {
		return s.telegramClient, nil
	}
	proxyURL, err := parseProxyURL(proxy)
	if err != nil {
		return nil, &SendError{Message: "telegram: stored proxy is invalid; edit the channel to fix it", Permanent: true}
	}
	return proxiedTelegramClient(s.proxyTransport(), proxyURL, sendTimeout), nil
}

func proxiedTelegramClient(transport *http.Transport, proxyURL *url.URL, timeout time.Duration) *http.Client {
	transport.Proxy = http.ProxyURL(proxyURL)
	transport.OnProxyConnectResponse = refuseProxyStatus
	transport.DisableKeepAlives = true
	return netguard.NewClient(transport, timeout)
}

// TelegramClient is an HTTP client for the Bot API that goes through proxy
// when one is set, checking the proxy's address like a channel's.
func TelegramClient(proxy string, network netguard.Policy, timeout time.Duration) (*http.Client, error) {
	if proxy == "" {
		return netguard.NewClient(http.DefaultTransport, timeout), nil
	}
	proxyURL, err := parseProxyURL(proxy)
	if err != nil {
		return nil, err
	}
	return proxiedTelegramClient(netguard.Transport(network), proxyURL, timeout), nil
}

// ValidateTelegramProxy checks a proxy URL as a channel's proxy is checked.
func ValidateTelegramProxy(raw string, network netguard.Policy) error {
	return validateProxy(raw, network)
}

// sendWebhook sends the fixed JSON payload, or the channel's body template
// rendered for n. Custom headers go first, so the X-Faultline headers always
// carry Faultline's own values.
func (s *Sender) sendWebhook(ctx context.Context, destination Destination, n Notification, deliveryID int64) (Reply, error) {
	sentAt := s.now()
	request := outgoing{url: destination.Target, contentType: contentTypeJSON, headers: http.Header{}}
	for _, header := range destination.Headers {
		if strings.EqualFold(header.Name, "Content-Type") {
			request.contentType = header.Value
			continue
		}
		request.headers.Set(header.Name, header.Value)
	}
	var err error
	if destination.BodyTemplate == "" {
		request.body, err = WebhookBody(n, deliveryID, sentAt)
	} else {
		request.body, err = RenderBodyTemplate(destination.BodyTemplate, n, deliveryID, sentAt)
	}
	if err != nil {
		return Reply{}, &SendError{Message: "webhook: render body: " + truncate(err.Error(), maxErrorRunes), Permanent: true}
	}
	request.headers.Set("X-Faultline-Event", WebhookEvent(n.Trigger))
	request.headers.Set("X-Faultline-Delivery", strconv.FormatInt(deliveryID, 10))
	if destination.Secret != "" {
		timestamp := strconv.FormatInt(sentAt.Unix(), 10)
		request.headers.Set("X-Faultline-Timestamp", timestamp)
		request.headers.Set("X-Faultline-Signature", "sha256="+WebhookSignature(destination.Secret, timestamp, request.body))
	}
	status, header, body, err := s.post(ctx, s.webhookClient, request)
	if err != nil {
		return Reply{}, transportError("webhook", destination, err)
	}
	reply := Reply{Status: status, Body: body}
	if status >= 200 && status < 300 {
		return reply, nil
	}
	return reply, &SendError{Message: fmt.Sprintf("webhook: HTTP %d", status), Permanent: !retryableStatus(status), RetryAfter: retryAfterHeader(header)}
}

// WebhookSignature is the hex HMAC-SHA256 of "<timestamp>.<body>" under
// secret. Signing the timestamp with the body lets a receiver reject a
// captured request replayed later.
func WebhookSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Sender) post(ctx context.Context, client *http.Client, out outgoing) (int, http.Header, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, out.url, bytes.NewReader(out.body))
	if err != nil {
		return 0, nil, nil, err
	}
	maps.Copy(request.Header, out.headers)
	request.Header.Set("Content-Type", out.contentType)
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, nil, err
	}
	reply, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	closeErr := response.Body.Close()
	if err != nil {
		return 0, nil, nil, err
	}
	if closeErr != nil {
		return 0, nil, nil, closeErr
	}
	return response.StatusCode, response.Header, reply, nil
}

// transportError strips the *url.Error wrapper, whose message repeats the
// full request URL — the Telegram bot token included. A refused destination
// is permanent: the address will not become allowed by retrying.
func transportError(prefix string, destination Destination, err error) *SendError {
	if urlError, ok := errors.AsType[*url.Error](err); ok {
		err = urlError.Err
	}
	_, refused := errors.AsType[*netguard.RefusedDestinationError](err)
	return &SendError{Message: prefix + ": " + truncate(blankSecrets(transportReason(err), destination), maxErrorRunes), Permanent: refused}
}

// transportReason returns the text only of errors that cannot quote what the
// destination sent: net/http puts a reply it cannot parse into its message, and
// that reply can echo the request.
func transportReason(err error) string {
	if refused, ok := errors.AsType[*netguard.RefusedDestinationError](err); ok {
		return refused.Error()
	}
	if refused, ok := errors.AsType[*proxyRefusedError](err); ok {
		return refused.Error()
	}
	if network, ok := errors.AsType[*net.OpError](err); ok {
		return network.Error()
	}
	if lookup, ok := errors.AsType[*net.DNSError](err); ok {
		return lookup.Error()
	}
	if certificate, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return certificate.Error()
	}
	if record, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return record.Error()
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return "timed out waiting for the destination"
	}
	switch {
	case errors.Is(err, http.ErrSchemeMismatch):
		return http.ErrSchemeMismatch.Error()
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the destination closed the connection before it finished its answer"
	default:
		return "the destination did not answer with valid HTTP"
	}
}

type proxyRefusedError struct{ status int }

func (e *proxyRefusedError) Error() string {
	return fmt.Sprintf("the proxy answered HTTP %d", e.status)
}

func refuseProxyStatus(_ context.Context, _ *url.URL, _ *http.Request, response *http.Response) error {
	if response.StatusCode != http.StatusOK {
		return &proxyRefusedError{status: response.StatusCode}
	}
	return nil
}

func retryableStatus(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
}

func retryAfterHeader(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}
