package notify

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestWebhookToALoopbackAddressIsRefusedBeforeConnecting(t *testing.T) {
	for name, target := range map[string]func(string) string{
		"by IP":                         func(url string) string { return url },
		"by a hostname resolving to it": func(url string) string { return strings.Replace(url, "127.0.0.1", "localhost", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusNoContent, "", nil)

			err := NewSender(SenderOptions{AllowPrivateNetworks: true}).Send(t.Context(), Destination{Kind: KindWebhook, Target: target(server.URL)}, sampleNotification, 1)

			failure, ok := errors.AsType[*SendError](err)
			if !ok || !failure.Permanent || !strings.HasPrefix(failure.Message, "webhook: destination address is not allowed: ") {
				t.Fatalf("Send = %#v, want a permanent refusal", err)
			}
			if captured.path != "" {
				t.Fatalf("the refused destination still received %s", captured.path)
			}
		})
	}
}

func TestTelegramIsNotSubjectToTheWebhookGuard(t *testing.T) {
	server, captured := recordingServer(t, http.StatusOK, `{"ok":true}`, nil)

	err := NewSender(SenderOptions{TelegramAPI: server.URL}).Send(t.Context(), Destination{Kind: KindTelegram, Target: "1", Secret: testBotToken}, sampleNotification, 1)

	if err != nil || captured.path == "" {
		t.Fatalf("Send = %v, path = %q; the Telegram client must not apply the webhook guard", err, captured.path)
	}
}

func TestEveryHTTPKindIsSubjectToTheWebhookGuard(t *testing.T) {
	for _, kind := range Kinds {
		if kind == KindTelegram {
			continue
		}
		t.Run(string(kind), func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, "ok", nil)
			target := strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + "/topic"

			err := NewSender(SenderOptions{AllowPrivateNetworks: true}).Send(t.Context(), Destination{Kind: kind, Target: target, Secret: "s"}, sampleNotification, 1)

			failure, ok := errors.AsType[*SendError](err)
			if !ok || !failure.Permanent || !strings.HasPrefix(failure.Message, string(kind)+": destination address is not allowed: ") {
				t.Fatalf("Send = %#v, want a permanent refusal", err)
			}
			if captured.path != "" {
				t.Fatalf("the refused destination still received %s", captured.path)
			}
		})
	}
}
