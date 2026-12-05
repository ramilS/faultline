package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

// ButtonAction is what an inline button under a Telegram issue message does.
type ButtonAction string

const (
	ActionResolve   ButtonAction = "r"
	ActionIgnore    ButtonAction = "i"
	ActionUnresolve ButtonAction = "u"
)

const (
	callbackPrefix = "fl1"
	// callbackMACBytes keeps the data well under Telegram's 64-byte
	// callback_data limit; 96 bits cannot be guessed by pressing buttons.
	callbackMACBytes = 12
	CallbackKeyBytes = 32
)

var ErrInvalidCallback = errors.New("invalid telegram callback data")

// CallbackSigner signs the callback data of inline buttons. Telegram returns
// callback data as the client sends it, and a client can send any bytes, so
// the issue and the action are bound to the bot under a server key: data
// cannot be edited into another issue or action, or replayed through another
// bot.
type CallbackSigner struct {
	key []byte
}

func NewCallbackSigner(key []byte) (*CallbackSigner, error) {
	if len(key) != CallbackKeyBytes {
		return nil, errors.New("telegram callback key must be 32 bytes")
	}
	return &CallbackSigner{key: append([]byte(nil), key...)}, nil
}

// Sign returns the callback data for action on issueID, sent by botID.
func (s *CallbackSigner) Sign(botID, issueID int64, action ButtonAction) string {
	issue := strconv.FormatInt(issueID, 10)
	return callbackPrefix + ":" + string(action) + ":" + issue + ":" + s.mac(botID, issue, action)
}

// Verify returns the issue and action data names, if botID signed it.
func (s *CallbackSigner) Verify(botID int64, data string) (int64, ButtonAction, error) {
	parts := strings.Split(data, ":")
	if len(parts) != 4 || parts[0] != callbackPrefix {
		return 0, "", ErrInvalidCallback
	}
	action := ButtonAction(parts[1])
	if action != ActionResolve && action != ActionIgnore && action != ActionUnresolve {
		return 0, "", ErrInvalidCallback
	}
	issueID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || issueID <= 0 || strconv.FormatInt(issueID, 10) != parts[2] {
		return 0, "", ErrInvalidCallback
	}
	if !hmac.Equal([]byte(parts[3]), []byte(s.mac(botID, parts[2], action))) {
		return 0, "", ErrInvalidCallback
	}
	return issueID, action, nil
}

func (s *CallbackSigner) mac(botID int64, issue string, action ButtonAction) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(callbackPrefix + "|" + strconv.FormatInt(botID, 10) + "|" + issue + "|" + string(action)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:callbackMACBytes])
}

// InlineButton and InlineKeyboard are the Bot API's InlineKeyboardButton and
// InlineKeyboardMarkup.
type InlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

type InlineKeyboard struct {
	InlineKeyboard [][]InlineButton `json:"inline_keyboard"`
}

// IssueKeyboard is the row of buttons for an issue in the given state: Resolve
// and Ignore while it is open, Unresolve once it is not.
func (s *CallbackSigner) IssueKeyboard(botID, issueID int64, open bool) InlineKeyboard {
	if !open {
		return InlineKeyboard{InlineKeyboard: [][]InlineButton{{
			{Text: "↩️ Unresolve", CallbackData: s.Sign(botID, issueID, ActionUnresolve)},
		}}}
	}
	return InlineKeyboard{InlineKeyboard: [][]InlineButton{{
		{Text: "✅ Resolve", CallbackData: s.Sign(botID, issueID, ActionResolve)},
		{Text: "🔕 Ignore", CallbackData: s.Sign(botID, issueID, ActionIgnore)},
	}}}
}

// BotID is the numeric id that starts a "<bot id>:<secret>" token.
func BotID(token string) (int64, bool) {
	prefix, _, found := strings.Cut(token, ":")
	if !found {
		return 0, false
	}
	id, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// ValidBotToken reports whether token has the shape @BotFather issues.
func ValidBotToken(token string) bool {
	return telegramToken.MatchString(token)
}
