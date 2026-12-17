import assert from "node:assert/strict";
import { test } from "node:test";

import { PLATFORMS } from "../features/projects/platforms.ts";
import { SETUP_PLATFORMS } from "../features/settings/setupPrompt.ts";
import { brandIconFor, type BrandCategory } from "./brandMatching.ts";

function assertTitles(category: BrandCategory, expected: Record<string, string | null>): void {
  for (const [value, title] of Object.entries(expected)) {
    assert.equal(brandIconFor(category, value)?.title ?? null, title, `${category}: ${value}`);
  }
}

test("operating systems match with and without a version", () => {
  assertTitles("os", {
    "iOS 17.2": "iOS",
    "iPadOS 17": "iOS",
    "Mac OS X 10.15": "macOS",
    macOS: "macOS",
    "watchOS 10": "Apple",
    "Android 14": "Android",
    "Ubuntu 22.04": "Ubuntu",
    "Linux 5.10": "Linux",
    "Windows 11": null,
    "Chrome OS": null,
    "": null
  });
});

test("browsers match by their own name, not by the engine or vendor they resemble", () => {
  assertTitles("browser", {
    "Chrome 120.0": "Google Chrome",
    "Chrome Mobile 120.0": "Google Chrome",
    "Chrome Mobile iOS": "Google Chrome",
    HeadlessChrome: "Google Chrome",
    "Mobile Safari 17": "Safari",
    "Firefox Mobile": "Firefox",
    "Opera Mini 8": "Opera",
    "Edge 120": null,
    "Microsoft Edge (Chromium)": null,
    "Samsung Internet 23": null,
    "Chrome OS": null,
    "Chrome OS 120": null,
    Chromium: null
  });
});

test("devices match only models whose maker is certain", () => {
  assertTitles("device", {
    "iPhone15,2": "Apple",
    "MacBookPro18,3": "Apple",
    "Mac14,2": "Apple",
    "Watch6,1": "Apple",
    "SM-G991B": "Samsung",
    samsung: "Samsung",
    "Pixel 8": "Google",
    "Redmi Note 10": "Xiaomi",
    HUAWEI: "Huawei",
    "2201117TG": null,
    "SM-": null,
    Machine: null,
    tablet: null
  });
});

test("runtimes match the names SDKs report", () => {
  assertTitles("runtime", {
    "node v20": "Node.js",
    "Node.js 20": "Node.js",
    "CPython 3.12": "Python",
    "OpenJDK 64-Bit Server VM": "OpenJDK",
    ".NET Framework 4.8": ".NET",
    "go1.25.14": "Go",
    "rustc 1.80": "Rust",
    Hermes: null,
    Google: null
  });
});

test("every platform offered in a picker has a brand, except the ones without a logo", () => {
  const values = [...PLATFORMS, ...SETUP_PLATFORMS].map((platform) => platform.value);
  const unbranded = values.filter((value) => brandIconFor("platform", value) === null);
  assert.deepEqual(unbranded, ["other", "java"]);
});

test("trackers and channels match by kind", () => {
  assertTitles("tracker", { linear: "Linear", github: "GitHub", gitlab: "GitLab", jira: "Jira", http: null, constructor: null });
  assertTitles("channel", {
    telegram: "Telegram",
    discord: "Discord",
    googlechat: "Google Chat",
    ntfy: "ntfy",
    zulip: "Zulip",
    slack: null,
    teams: null,
    gotify: null,
    webhook: null
  });
});
