package inboundfilter

import "testing"

func mustCompile(t *testing.T, config Config) *Filter {
	t.Helper()
	normalized, err := Normalize(config)
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	filter, err := Compile(normalized)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return filter
}

func TestScriptErrorPreset(t *testing.T) {
	filter := mustCompile(t, Config{Presets: []PresetID{PresetScriptError}})
	cases := []struct {
		name  string
		event Event
		drop  bool
	}{
		{"message without stack", Event{Message: "Script error."}, true},
		{"exception value without dot", Event{ExceptionTypes: []string{"Error"}, ExceptionValues: []string{"Script error"}}, true},
		{"with stack trace", Event{ExceptionValues: []string{"Script error."}, HasStacktrace: true}, false},
		{"other message", Event{Message: "Script error in checkout"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, dropped := filter.Match(tc.event)
			if dropped != tc.drop {
				t.Fatalf("Match = %v, want %v", dropped, tc.drop)
			}
			if dropped && key != "preset:script_error" {
				t.Fatalf("key = %q", key)
			}
		})
	}
}

func TestBrowserExtensionsPreset(t *testing.T) {
	filter := mustCompile(t, Config{Presets: []PresetID{PresetBrowserExtensions}})
	for _, url := range []string{
		"chrome-extension://abcdef/content.js",
		"moz-extension://1234/inject.js",
		"safari-extension://com.example/script.js",
		"safari-web-extension://ABC/content.js",
		"Chrome-Extension://upper/case.js",
	} {
		if _, dropped := filter.Match(Event{ThrowingFrameURLs: []string{url}}); !dropped {
			t.Errorf("%s was kept", url)
		}
	}
	for _, url := range []string{"https://app.example.com/main.js", "app:///main.js", ""} {
		if _, dropped := filter.Match(Event{ThrowingFrameURLs: []string{url}}); dropped {
			t.Errorf("%q was dropped", url)
		}
	}
}

func TestCrawlersPreset(t *testing.T) {
	filter := mustCompile(t, Config{Presets: []PresetID{PresetCrawlers}})
	for _, agent := range []string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)",
		"Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/13.1.1 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)",
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/120.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Unknown; Linux x86_64) AppleWebKit/538.1 (KHTML, like Gecko) PhantomJS/2.1.1 Safari/538.1",
		"Mozilla/5.0 (Linux; Android 11; moto g power (2022)) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/109.0 Mobile Safari/537.36 Chrome-Lighthouse",
		"Mozilla/5.0 (compatible; SomeNewCrawler/1.0)",
	} {
		if _, dropped := filter.Match(Event{UserAgent: agent}); !dropped {
			t.Errorf("crawler kept: %s", agent)
		}
	}
	for _, agent := range []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Linux; Android 10; Cubot X30) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36",
		"okhttp/4.12.0",
		"python-requests/2.31.0",
		"",
	} {
		if _, dropped := filter.Match(Event{UserAgent: agent}); dropped {
			t.Errorf("browser dropped: %q", agent)
		}
	}
}

func TestPresetsOffDropNothing(t *testing.T) {
	filter := mustCompile(t, Config{})
	event := Event{Message: "Script error.", UserAgent: "Googlebot/2.1", ThrowingFrameURLs: []string{"chrome-extension://x/y.js"}}
	if _, dropped := filter.Match(event); dropped {
		t.Fatal("an empty configuration dropped an event")
	}
}
