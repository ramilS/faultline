import assert from "node:assert/strict";
import { test } from "node:test";

import { SETUP_PLATFORMS, buildSetupPrompt, setupPlatformFor } from "./setupPrompt.ts";

const BASE = { origin: "https://faultline.example.com", slug: "web", dsn: "https://abc123@faultline.example.com/4" };

test("every platform names this project's DSN, slug and issue list", () => {
  for (const { value } of SETUP_PLATFORMS) {
    const prompt = buildSetupPrompt({ ...BASE, platform: value });

    assert.ok(prompt.includes("- DSN: https://abc123@faultline.example.com/4"), value);
    assert.ok(prompt.includes("- Project slug: web"), value);
    assert.ok(prompt.includes("https://faultline.example.com/web/issues"), value);
    assert.ok(prompt.includes("Faultline test"), value);
  }
});

test("platforms with artifact uploads send the user to the artifact token screen", () => {
  for (const platform of ["javascript-browser", "node", "react-native", "android", "ios", "java"] as const) {
    const prompt = buildSetupPrompt({ ...BASE, platform });

    assert.ok(prompt.includes("https://faultline.example.com/web/settings/artifact-tokens"), platform);
    assert.ok(prompt.includes("SENTRY_AUTH_TOKEN"), platform);
  }
  for (const platform of ["python", "go", "dotnet", "php"] as const) {
    assert.ok(!buildSetupPrompt({ ...BASE, platform }).includes("/settings/artifact-tokens"), platform);
  }
});

test("upload tooling points at this Faultline", () => {
  assert.ok(buildSetupPrompt({ ...BASE, platform: "android" }).includes('url = "https://faultline.example.com"; org = "faultline"; projectName = "web"'));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "ios" }).includes("SENTRY_URL=https://faultline.example.com SENTRY_ORG=faultline SENTRY_PROJECT=web"));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "react-native" }).includes("defaults.url=https://faultline.example.com"));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "javascript-browser" }).includes('url: "https://faultline.example.com"'));
});

test("without a visible DSN the prompt asks for one instead of carrying a masked value", () => {
  const prompt = buildSetupPrompt({ ...BASE, dsn: null, platform: "python" });

  assert.ok(prompt.includes("- DSN: ask me for it"));
});

test("the project's platform picks the closest setup platform", () => {
  const cases: [string | undefined, string][] = [
    [undefined, "javascript-browser"],
    ["javascript", "javascript-browser"],
    ["nestjs", "node"],
    ["python-django", "python"],
    ["php-laravel", "php"],
    ["jvm-spring", "java"],
    ["scala", "java"],
    ["kotlin-multiplatform", "java"],
    ["android", "android"],
    ["ios", "ios"],
    ["go", "go"],
    ["ruby", "javascript-browser"]
  ];
  for (const [project, expected] of cases) {
    assert.equal(setupPlatformFor(project), expected, String(project));
  }
});
