package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func testSigner(t *testing.T) *CallbackSigner {
	t.Helper()
	signer, err := NewCallbackSigner(bytes.Repeat([]byte{7}, CallbackKeyBytes))
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return signer
}

func TestCallbackDataRoundTripsAndFitsTelegramsLimit(t *testing.T) {
	signer := testSigner(t)
	for _, action := range []ButtonAction{ActionResolve, ActionIgnore, ActionUnresolve} {
		data := signer.Sign(123456789, 9223372036854775807, action)
		if len(data) > 64 {
			t.Fatalf("callback data %q is %d bytes, over Telegram's 64", data, len(data))
		}
		issueID, got, err := signer.Verify(123456789, data)
		if err != nil || issueID != 9223372036854775807 || got != action {
			t.Fatalf("Verify(%q) = %d, %q, %v", data, issueID, got, err)
		}
	}
}

func TestCallbackDataCannotBeEditedOrReplayed(t *testing.T) {
	signer := testSigner(t)
	data := signer.Sign(111111, 42, ActionResolve)
	other, err := NewCallbackSigner(bytes.Repeat([]byte{8}, CallbackKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		signer *CallbackSigner
		botID  int64
		data   string
	}{
		"another issue":         {signer, 111111, strings.Replace(data, ":42:", ":43:", 1)},
		"another action":        {signer, 111111, strings.Replace(data, "fl1:r:", "fl1:i:", 1)},
		"another bot":           {signer, 222222, data},
		"another server key":    {other, 111111, data},
		"a padded issue id":     {signer, 111111, strings.Replace(data, ":42:", ":042:", 1)},
		"an unknown action":     {signer, 111111, strings.Replace(data, "fl1:r:", "fl1:x:", 1)},
		"no signature":          {signer, 111111, "fl1:r:42"},
		"another prefix":        {signer, 111111, strings.Replace(data, "fl1:", "fl2:", 1)},
		"an empty callback":     {signer, 111111, ""},
		"a truncated signature": {signer, 111111, data[:len(data)-1]},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := testCase.signer.Verify(testCase.botID, testCase.data); !errors.Is(err, ErrInvalidCallback) {
				t.Fatalf("Verify(%q) error = %v, want ErrInvalidCallback", testCase.data, err)
			}
		})
	}
}

func TestIssueKeyboardOffersResolveAndIgnoreOnlyWhileOpen(t *testing.T) {
	signer := testSigner(t)
	open := signer.IssueKeyboard(111111, 5, true).InlineKeyboard[0]
	if len(open) != 2 || open[0].Text != "✅ Resolve" || open[1].Text != "🔕 Ignore" {
		t.Fatalf("open keyboard = %+v", open)
	}
	closed := signer.IssueKeyboard(111111, 5, false).InlineKeyboard[0]
	if len(closed) != 1 || closed[0].Text != "↩️ Unresolve" {
		t.Fatalf("closed keyboard = %+v", closed)
	}
	if _, action, err := signer.Verify(111111, closed[0].CallbackData); err != nil || action != ActionUnresolve {
		t.Fatalf("Unresolve button data = %q (%v, %v)", closed[0].CallbackData, action, err)
	}
}

func TestTelegramSendAddsButtonsOnlyWhenTheChannelHasThem(t *testing.T) {
	cases := map[string]struct {
		buttons      bool
		notification Notification
		want         string
	}{
		"buttons on, issue message":   {true, sampleNotification, `"callback_data":"fl1:r:7:`},
		"buttons on, threshold alert": {true, Notification{Trigger: TriggerThreshold, ProjectSlug: "shop", ProjectName: "Shop", IssueID: 7, Title: "boom", Level: "error", Threshold: &Threshold{Count: 100, WindowMinutes: 10}}, `"callback_data":"fl1:r:7:`},
		"buttons on, issue resolved":  {true, Notification{Trigger: TriggerResolved, ProjectSlug: "shop", ProjectName: "Shop", IssueID: 7, Title: "boom", Level: "error"}, `"callback_data":"fl1:u:7:`},
		"buttons on, issue ignored":   {true, Notification{Trigger: TriggerIgnored, ProjectSlug: "shop", ProjectName: "Shop", IssueID: 7, Title: "boom", Level: "error"}, `"callback_data":"fl1:u:7:`},
		"buttons on, new release":     {true, Notification{Trigger: TriggerRelease, ProjectSlug: "shop", ProjectName: "Shop", IssueID: 7, Title: "boom", Level: "error", Release: "1.0"}, ""},
		"buttons off":                 {false, sampleNotification, ""},
		"buttons on, test message":    {true, Notification{Trigger: TriggerTest, Title: "test", Level: "info"}, ""},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, `{"ok":true,"result":{}}`, nil)
			sender := NewSender(SenderOptions{TelegramAPI: server.URL, Buttons: testSigner(t)})
			destination := Destination{Kind: KindTelegram, Target: "-100", Secret: testBotToken, TelegramButtons: testCase.buttons}

			if _, err := sender.Send(t.Context(), destination, testCase.notification, 1); err != nil {
				t.Fatalf("send: %v", err)
			}

			var body map[string]json.RawMessage
			if err := json.Unmarshal(captured.body, &body); err != nil {
				t.Fatalf("body: %v", err)
			}
			markup, has := body["reply_markup"]
			if has != (testCase.want != "") {
				t.Fatalf("reply_markup present = %v, want %q (body %s)", has, testCase.want, captured.body)
			}
			if has && !strings.Contains(string(markup), testCase.want) {
				t.Fatalf("reply_markup = %s, want %s", markup, testCase.want)
			}
		})
	}
}

func TestTelegramSendWithoutATokenFailsPermanentlyWithoutCallingTelegram(t *testing.T) {
	server, captured := recordingServer(t, http.StatusOK, `{"ok":true}`, nil)

	_, err := telegramSender(server).Send(t.Context(), Destination{Kind: KindTelegram, Target: "42"}, sampleNotification, 1)

	var failure *SendError
	if !errors.As(err, &failure) || !failure.Permanent {
		t.Fatalf("error = %v, want a permanent SendError", err)
	}
	if captured.path != "" {
		t.Fatalf("Telegram was called at %q", captured.path)
	}
}

func TestBotID(t *testing.T) {
	cases := map[string]struct {
		token string
		want  int64
		ok    bool
	}{
		"a token":      {testBotToken, 123456789, true},
		"no colon":     {"123456789", 0, false},
		"not a number": {"abc:def", 0, false},
		"zero":         {"0:def", 0, false},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			got, ok := BotID(testCase.token)
			if got != testCase.want || ok != testCase.ok {
				t.Fatalf("BotID(%q) = %d, %v", testCase.token, got, ok)
			}
		})
	}
}
