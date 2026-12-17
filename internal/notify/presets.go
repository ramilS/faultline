package notify

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/ramilS/faultline/internal/outbound"
)

type messageParts struct {
	headline    string
	project     string
	title       string
	culprit     string
	level       string
	levelIcon   string
	environment string
	details     []messageDetail
	url         string
}

// messageDetail is a labelled line some triggers add under the title: the
// release a new-release notification announces, or the threshold a frequency
// alert reached. Value may come from an SDK and must be escaped like a title.
type messageDetail struct {
	label string
	value string
}

func notificationDetails(n Notification) []messageDetail {
	var details []messageDetail
	if n.Release != "" {
		details = append(details, messageDetail{label: "Release", value: outbound.OneLine(n.Release)})
	}
	if frequency := n.Frequency(); frequency != "" {
		details = append(details, messageDetail{label: "Frequency", value: frequency})
	}
	return append(details, spikeDetails(n.Spike)...)
}

func newMessageParts(n Notification) messageParts {
	emoji := n.ProjectEmoji
	if emoji == "" {
		emoji = "📁"
	}
	return messageParts{
		headline:    triggerIcon(n.Trigger) + " " + headline(n.Trigger),
		project:     emoji + " " + outbound.OneLine(n.ProjectName),
		title:       outbound.OneLine(outbound.Truncate(n.ShownTitle(), maxTitleRunes)),
		culprit:     outbound.OneLine(outbound.Truncate(n.ShownCulprit(), maxCulpritRunes)),
		level:       n.Level,
		levelIcon:   levelIcon(n.Level),
		environment: outbound.OneLine(n.Environment),
		details:     notificationDetails(n),
		url:         n.IssueURL,
	}
}

func (m messageParts) summary() string {
	return m.headline + " · " + m.project
}

func (m messageParts) levelLine() string {
	line := "Level: " + m.levelIcon + " " + m.level
	if m.environment != "" {
		line += " · Environment: " + m.environment
	}
	return line
}

// PlainText is the message as plain text, used by ntfy and Gotify and
// offered to webhook templates as .Text.
func PlainText(n Notification) string {
	m := newMessageParts(n)
	lines := []string{m.summary(), m.title}
	for _, detail := range m.details {
		lines = append(lines, detail.label+": "+detail.value)
	}
	if m.culprit != "" {
		lines = append(lines, "Location: "+m.culprit)
	}
	lines = append(lines, m.levelLine())
	if m.url != "" {
		lines = append(lines, m.url)
	}
	return strings.Join(lines, "\n")
}

func jsonRequest(endpoint string, payload any) (outbound.Request, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return outbound.Request{}, err
	}
	return outbound.Request{Method: http.MethodPost, URL: endpoint, Body: body, ContentType: outbound.ContentTypeJSON, Headers: http.Header{}}, nil
}

type textMessage struct {
	Text string `json:"text"`
}

type slackMessage struct {
	Text        string `json:"text"`
	UnfurlLinks bool   `json:"unfurl_links"`
	UnfurlMedia bool   `json:"unfurl_media"`
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// slackRequest escapes &, < and >, Slack's only control characters, so an
// issue title cannot form a <!channel> mention or a link.
func slackRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	var text strings.Builder
	fmt.Fprintf(&text, "*%s* · %s\n>%s", slackEscaper.Replace(m.headline), slackEscaper.Replace(m.project), slackEscaper.Replace(m.title))
	for _, detail := range m.details {
		fmt.Fprintf(&text, "\n*%s:* %s", detail.label, slackEscaper.Replace(detail.value))
	}
	if m.culprit != "" {
		fmt.Fprintf(&text, "\n*Location:* `%s`", slackEscaper.Replace(m.culprit))
	}
	fmt.Fprintf(&text, "\n*Level:* %s `%s`", m.levelIcon, slackEscaper.Replace(m.level))
	if m.environment != "" {
		fmt.Fprintf(&text, "  *Environment:* `%s`", slackEscaper.Replace(m.environment))
	}
	if m.url != "" {
		fmt.Fprintf(&text, "\n<%s|Open in Faultline →>", slackEscaper.Replace(m.url))
	}
	return jsonRequest(destination.Target, slackMessage{Text: text.String()})
}

type discordEmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

type discordEmbed struct {
	Title       string              `json:"title"`
	Description string              `json:"description"`
	URL         string              `json:"url,omitempty"`
	Color       int                 `json:"color"`
	Fields      []discordEmbedField `json:"fields"`
}

type discordAllowedMentions struct {
	Parse []string `json:"parse"`
}

type discordMessage struct {
	Embeds          []discordEmbed         `json:"embeds"`
	AllowedMentions discordAllowedMentions `json:"allowed_mentions"`
}

var discordEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`)

// discordRequest disables every mention with allowed_mentions, so an issue
// title containing @everyone pings nobody.
func discordRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	description := discordEscaper.Replace(m.title)
	if m.culprit != "" {
		description += "\n**Location:** " + discordEscaper.Replace(m.culprit)
	}
	var fields []discordEmbedField
	for _, detail := range m.details {
		fields = append(fields, discordEmbedField{Name: detail.label, Value: discordEscaper.Replace(detail.value), Inline: true})
	}
	fields = append(fields, discordEmbedField{Name: "Level", Value: m.levelIcon + " " + m.level, Inline: true})
	if m.environment != "" {
		fields = append(fields, discordEmbedField{Name: "Environment", Value: discordEscaper.Replace(m.environment), Inline: true})
	}
	embed := discordEmbed{
		Title:       outbound.Truncate(m.summary(), 256),
		Description: description,
		URL:         m.url,
		Color:       levelColor(m.level),
		Fields:      fields,
	}
	return jsonRequest(destination.Target, discordMessage{Embeds: []discordEmbed{embed}, AllowedMentions: discordAllowedMentions{Parse: []string{}}})
}

func levelColor(level string) int {
	switch level {
	case levelFatal:
		return 0x8b0000
	case levelError:
		return 0xe03e2d
	case levelWarning:
		return 0xf2a900
	case levelInfo:
		return 0x2d7ff9
	}
	return 0x808080
}

type teamsFact struct {
	Title string `json:"title"`
	Value string `json:"value"`
}

type teamsElement struct {
	Type   string      `json:"type"`
	Text   string      `json:"text,omitempty"`
	Weight string      `json:"weight,omitempty"`
	Size   string      `json:"size,omitempty"`
	Wrap   bool        `json:"wrap,omitempty"`
	Facts  []teamsFact `json:"facts,omitempty"`
}

type teamsAction struct {
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type teamsCard struct {
	Schema  string         `json:"$schema"`
	Type    string         `json:"type"`
	Version string         `json:"version"`
	Body    []teamsElement `json:"body"`
	Actions []teamsAction  `json:"actions,omitempty"`
}

type teamsAttachment struct {
	ContentType string    `json:"contentType"`
	ContentURL  *string   `json:"contentUrl"`
	Content     teamsCard `json:"content"`
}

type teamsMessage struct {
	Type        string            `json:"type"`
	Attachments []teamsAttachment `json:"attachments"`
}

// teamsRequest posts the message envelope a Teams "Post to a channel when a
// webhook request is received" workflow expects, carrying an Adaptive Card.
// Version 1.2 is the one Microsoft's own webhook examples use.
func teamsRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	var facts []teamsFact
	for _, detail := range m.details {
		facts = append(facts, teamsFact{Title: detail.label, Value: detail.value})
	}
	if m.culprit != "" {
		facts = append(facts, teamsFact{Title: "Location", Value: m.culprit})
	}
	facts = append(facts, teamsFact{Title: "Level", Value: m.levelIcon + " " + m.level})
	if m.environment != "" {
		facts = append(facts, teamsFact{Title: "Environment", Value: m.environment})
	}
	card := teamsCard{
		Schema:  "http://adaptivecards.io/schemas/adaptive-card.json",
		Type:    "AdaptiveCard",
		Version: "1.2",
		Body: []teamsElement{
			{Type: "TextBlock", Text: m.summary(), Weight: "Bolder", Size: "Medium", Wrap: true},
			{Type: "TextBlock", Text: m.title, Wrap: true},
			{Type: "FactSet", Facts: facts},
		},
	}
	if m.url != "" {
		card.Actions = []teamsAction{{Type: "Action.OpenUrl", Title: "Open in Faultline", URL: m.url}}
	}
	return jsonRequest(destination.Target, teamsMessage{
		Type:        "message",
		Attachments: []teamsAttachment{{ContentType: "application/vnd.microsoft.card.adaptive", Content: card}},
	})
}

// googleChatEscaper swaps < and > for look-alikes: Google Chat documents no
// escape for them, and in text they form <users/all> mentions and links.
var googleChatEscaper = strings.NewReplacer("<", "‹", ">", "›")

func googleChatRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	var text strings.Builder
	fmt.Fprintf(&text, "*%s* · %s\n%s", m.headline, googleChatEscaper.Replace(m.project), googleChatEscaper.Replace(m.title))
	for _, detail := range m.details {
		fmt.Fprintf(&text, "\n*%s:* %s", detail.label, googleChatEscaper.Replace(detail.value))
	}
	if m.culprit != "" {
		fmt.Fprintf(&text, "\n*Location:* `%s`", googleChatEscaper.Replace(m.culprit))
	}
	fmt.Fprintf(&text, "\n*Level:* %s %s", m.levelIcon, m.level)
	if m.environment != "" {
		fmt.Fprintf(&text, " · *Environment:* %s", googleChatEscaper.Replace(m.environment))
	}
	if m.url != "" {
		fmt.Fprintf(&text, "\n<%s|Open in Faultline →>", m.url)
	}
	return jsonRequest(destination.Target, textMessage{Text: text.String()})
}

func plainBody(m messageParts) string {
	lines := []string{m.title}
	for _, detail := range m.details {
		lines = append(lines, detail.label+": "+detail.value)
	}
	if m.culprit != "" {
		lines = append(lines, "Location: "+m.culprit)
	}
	lines = append(lines, m.levelLine())
	return strings.Join(lines, "\n")
}

// ntfyTopic splits a topic URL into the server root, which takes JSON
// publishes, and the topic, which is its last path segment.
func ntfyTopic(target string) (root, topic string, err error) {
	parsed, err := url.Parse(target)
	if err != nil {
		return "", "", err
	}
	path := strings.TrimRight(parsed.Path, "/")
	slash := strings.LastIndex(path, "/")
	if slash < 0 || path[slash+1:] == "" {
		return "", "", fmt.Errorf("no topic in the URL path")
	}
	topic = path[slash+1:]
	parsed.Path = path[:slash+1]
	parsed.RawPath = ""
	return parsed.String(), topic, nil
}

type ntfyMessage struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click,omitempty"`
}

func ntfyPriority(level string) int {
	switch level {
	case levelFatal:
		return 5
	case levelError:
		return 4
	case levelWarning:
		return 3
	}
	return 2
}

func ntfyRequest(destination Destination, n Notification) (outbound.Request, error) {
	root, topic, err := ntfyTopic(destination.Target)
	if err != nil {
		return outbound.Request{}, err
	}
	m := newMessageParts(n)
	request, err := jsonRequest(root, ntfyMessage{
		Topic: topic, Title: m.summary(), Message: plainBody(m), Priority: ntfyPriority(m.level), Tags: []string{m.level}, Click: m.url,
	})
	if err != nil {
		return outbound.Request{}, err
	}
	if destination.Secret != "" {
		request.Headers.Set("Authorization", "Bearer "+destination.Secret)
	}
	return request, nil
}

func gotifyPriority(level string) int {
	switch level {
	case levelFatal:
		return 10
	case levelError:
		return 8
	case levelWarning:
		return 5
	}
	return 2
}

type gotifyClick struct {
	URL string `json:"url"`
}

type gotifyNotification struct {
	Click gotifyClick `json:"click"`
}

type gotifyDisplay struct {
	ContentType string `json:"contentType"`
}

type gotifyExtras struct {
	Display      gotifyDisplay       `json:"client::display"`
	Notification *gotifyNotification `json:"client::notification,omitempty"`
}

type gotifyMessage struct {
	Title    string       `json:"title"`
	Message  string       `json:"message"`
	Priority int          `json:"priority"`
	Extras   gotifyExtras `json:"extras"`
}

func gotifyRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	payload := gotifyMessage{
		Title:    m.summary(),
		Message:  plainBody(m),
		Priority: gotifyPriority(m.level),
		Extras:   gotifyExtras{Display: gotifyDisplay{ContentType: "text/plain"}},
	}
	if m.url != "" {
		payload.Extras.Notification = &gotifyNotification{Click: gotifyClick{URL: m.url}}
		payload.Message += "\n" + m.url
	}
	request, err := jsonRequest(strings.TrimRight(destination.Target, "/")+"/message", payload)
	if err != nil {
		return outbound.Request{}, err
	}
	request.Headers.Set("X-Gotify-Key", destination.Secret)
	return request, nil
}

// zulipRequest puts the issue title and location in a code block, where
// Zulip renders no @**all** wildcard mention.
func zulipRequest(destination Destination, n Notification) (outbound.Request, error) {
	m := newMessageParts(n)
	var content strings.Builder
	fmt.Fprintf(&content, "**%s** · %s\n", m.headline, m.project)
	block := m.title
	if m.culprit != "" {
		block += "\nat " + m.culprit
	}
	fence := codeFence(block)
	fmt.Fprintf(&content, "%stext\n%s\n%s\n", fence, block, fence)
	for _, detail := range m.details {
		fmt.Fprintf(&content, "**%s:** `%s`\n", detail.label, strings.ReplaceAll(detail.value, "`", "'"))
	}
	fmt.Fprintf(&content, "**Level:** %s `%s`", m.levelIcon, m.level)
	if m.environment != "" {
		fmt.Fprintf(&content, " · **Environment:** `%s`", strings.ReplaceAll(m.environment, "`", "'"))
	}
	if m.url != "" {
		fmt.Fprintf(&content, "\n[Open in Faultline →](%s)", m.url)
	}
	to, err := json.Marshal(destination.Settings.Stream)
	if err != nil {
		return outbound.Request{}, err
	}
	form := url.Values{}
	form.Set("type", "stream")
	form.Set("to", string(to))
	form.Set("topic", destination.Settings.Topic)
	form.Set("content", content.String())
	headers := http.Header{}
	credentials := destination.Settings.BotEmail + ":" + destination.Secret
	headers.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credentials)))
	return outbound.Request{
		Method: http.MethodPost, URL: strings.TrimRight(destination.Target, "/") + "/api/v1/messages",
		Body:        []byte(form.Encode()),
		ContentType: "application/x-www-form-urlencoded",
		Headers:     headers,
	}, nil
}

// codeFence returns a backtick fence longer than any backtick run in text,
// so the text cannot close the block early.
func codeFence(text string) string {
	longest, run := 0, 0
	for _, character := range text {
		if character == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

// describeReply pulls a short reason out of a refusing service's reply: the
// message field of a JSON error, or a short plain-text body such as Slack's
// "invalid_token". A reply can echo the request, so the destination's secrets
// are blanked.
func describeReply(reply []byte, destination Destination) string {
	var parsed map[string]any
	if json.Unmarshal(reply, &parsed) == nil {
		for _, key := range []string{"msg", "message", "errorDescription", "error_description", "error"} {
			if text, ok := parsed[key].(string); ok && text != "" {
				return outbound.Truncate(outbound.OneLine(blankSecrets(text, destination)), maxErrorRunes)
			}
			if nested, ok := parsed[key].(map[string]any); ok {
				if text, ok := nested["message"].(string); ok && text != "" {
					return outbound.Truncate(outbound.OneLine(blankSecrets(text, destination)), maxErrorRunes)
				}
			}
		}
		return ""
	}
	text := outbound.OneLine(blankSecrets(string(reply), destination))
	if text == "" || len(text) > 200 || strings.ContainsAny(text, "<{") {
		return ""
	}
	return text
}
