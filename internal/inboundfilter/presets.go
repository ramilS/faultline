package inboundfilter

import (
	"regexp"
	"slices"
	"strings"
)

type PresetID string

const (
	PresetScriptError       PresetID = "script_error"
	PresetBrowserExtensions PresetID = "browser_extensions"
	PresetCrawlers          PresetID = "crawlers"
)

type Preset struct {
	ID          PresetID `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
}

var catalogue = []Preset{
	{
		ID:          PresetScriptError,
		Name:        "Cross-origin script errors",
		Description: `"Script error." without a stack trace: the browser hid a cross-origin error, so nothing in it can be acted on.`,
	},
	{
		ID:          PresetBrowserExtensions,
		Name:        "Browser extensions",
		Description: "Errors thrown from a browser extension's code (chrome-extension://, moz-extension://, safari-extension:// and similar frames).",
	},
	{
		ID:          PresetCrawlers,
		Name:        "Bots, crawlers and headless browsers",
		Description: "Events whose user agent is a known search, AI or social crawler, an uptime or performance checker, or a headless browser.",
	},
}

func Presets() []Preset { return slices.Clone(catalogue) }

func isScriptError(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == "Script error." || trimmed == "Script error"
}

var extensionSchemes = []string{
	"chrome-extension://",
	"moz-extension://",
	"safari-extension://",
	"safari-web-extension://",
	"ms-browser-extension://",
	"edge-extension://",
	"chrome://",
	"resource://",
}

func isExtensionURL(url string) bool {
	lowered := strings.ToLower(strings.TrimSpace(url))
	return slices.ContainsFunc(extensionSchemes, func(scheme string) bool { return strings.HasPrefix(lowered, scheme) })
}

// crawlerUserAgent names crawlers explicitly rather than matching any "bot"
// substring, which would also catch phone models such as "Cubot". HTTP
// libraries (curl, okhttp, python-requests) are left out: a server-side
// event records the user agent of the request it served, and an API client's
// request failing is a real error.
var crawlerUserAgent = regexp.MustCompile(`(?i)` +
	`googlebot|adsbot-google|mediapartners-google|feedfetcher-google|google-inspectiontool|storebot-google|` +
	`bingbot|bingpreview|msnbot|adidxbot|slurp|duckduckbot|baiduspider|yandex(?:bot|images|metrika)|sogou|exabot|` +
	`applebot|petalbot|bytespider|seznambot|qwantify|` +
	`ahrefsbot|semrushbot|mj12bot|dotbot|rogerbot|blexbot|dataforseobot|` +
	`gptbot|chatgpt-user|oai-searchbot|claudebot|claude-web|anthropic-ai|ccbot|perplexitybot|amazonbot|` +
	`facebookexternalhit|facebookcatalog|meta-externalagent|twitterbot|linkedinbot|slackbot|slack-imgproxy|` +
	`discordbot|telegrambot|whatsapp|pinterestbot|redditbot|embedly|skypeuripreview|` +
	`ia_archiver|archive\.org_bot|pingdom|uptimerobot|statuscake|site24x7|newrelicpinger|datadog(?:hq)?-synthetics|` +
	`lighthouse|pagespeed|gtmetrix|` +
	`headlesschrome|phantomjs|slimerjs|electron-headless|` +
	`compatible;[^)]*(?:bot|crawler|spider)\b`)

func isCrawler(userAgent string) bool {
	return userAgent != "" && crawlerUserAgent.MatchString(userAgent)
}
