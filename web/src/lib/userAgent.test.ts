import assert from "node:assert/strict";
import { test } from "node:test";

import { describeUserAgent } from "./userAgent.ts";

const cases: ReadonlyArray<[string, string, string]> = [
  [
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    "Chrome on macOS",
    "Chrome carries a Safari token too"
  ],
  [
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0",
    "Edge on Windows",
    "Edge carries a Chrome token too"
  ],
  [
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 OPR/115.0.0.0",
    "Opera on Linux",
    "Opera carries a Chrome token too"
  ],
  ["Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "Firefox on Linux", "desktop Firefox"],
  [
    "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
    "Safari on iOS",
    "an iPhone also says Mac OS X"
  ],
  [
    "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1",
    "Chrome on iOS",
    "Chrome on iOS names itself CriOS"
  ],
  [
    "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
    "Chrome on Android",
    "Android also says Linux"
  ],
  [
    "Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    "Chrome on ChromeOS",
    "ChromeOS also says X11"
  ],
  ["curl/8.7.1", "curl/8.7.1", "a non-browser client is shown as sent"],
  ["Mozilla/5.0 (Windows NT 10.0) SomeBrowser/1.0", "Windows", "an unknown browser still names the system"],
  ["", "Unknown device", "no User-Agent recorded"],
  ["   ", "Unknown device", "a blank User-Agent"]
];

for (const [userAgent, expected, reason] of cases) {
  test(`describeUserAgent renders ${JSON.stringify(expected)} — ${reason}`, () => {
    assert.equal(describeUserAgent(userAgent), expected);
  });
}
