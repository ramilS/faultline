import assert from "node:assert/strict";
import { test } from "node:test";

import { SETUP_PLATFORMS, buildSetupPrompt, setupPlatformFor } from "./setupPrompt.ts";

const BASE = { origin: "https://polundra.example.com", slug: "web", dsn: "https://abc123@polundra.example.com/4" };

test("every platform names this project's DSN, slug and issue list", () => {
  for (const { value } of SETUP_PLATFORMS) {
    const prompt = buildSetupPrompt({ ...BASE, platform: value });

    assert.ok(prompt.includes("- DSN: https://abc123@polundra.example.com/4"), value);
    assert.ok(prompt.includes("- Project slug: web"), value);
    assert.ok(prompt.includes("https://polundra.example.com/web/issues"), value);
    assert.ok(prompt.includes("Polundra test"), value);
  }
});

test("platforms with artifact uploads send the user to the artifact token screen", () => {
  for (const platform of ["javascript-browser", "node", "react-native", "android", "ios", "java"] as const) {
    const prompt = buildSetupPrompt({ ...BASE, platform });

    assert.ok(prompt.includes("https://polundra.example.com/web/settings/debug-files"), platform);
    assert.ok(prompt.includes("SENTRY_AUTH_TOKEN"), platform);
  }
  for (const platform of ["python", "go", "dotnet", "php"] as const) {
    assert.ok(!buildSetupPrompt({ ...BASE, platform }).includes("/settings/debug-files"), platform);
  }
});

test("upload tooling points at this Polundra", () => {
  assert.ok(buildSetupPrompt({ ...BASE, platform: "android" }).includes('url = "https://polundra.example.com"; org = "polundra"; projectName = "web"'));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "ios" }).includes("SENTRY_URL=https://polundra.example.com SENTRY_ORG=polundra SENTRY_PROJECT=web"));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "react-native" }).includes("defaults.url=https://polundra.example.com"));
  assert.ok(buildSetupPrompt({ ...BASE, platform: "javascript-browser" }).includes('url: "https://polundra.example.com"'));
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
