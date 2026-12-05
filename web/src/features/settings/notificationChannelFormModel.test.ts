import assert from "node:assert/strict";
import { test } from "node:test";

import type { NotificationChannel } from "../../api.ts";
import {
  channelFormErrors,
  channelHealth,
  hasChannelFormError,
  initialChannelFormValues,
  parseEnvironments,
  toChannelInput,
  type ChannelFormValues
} from "./notificationChannelFormModel.ts";

const stored: NotificationChannel = {
  id: 3,
  name: "Ops",
  kind: "telegram",
  target: "-100",
  has_secret: true,
  proxy: "socks5://bot:xxxxx@proxy.example.com:1080",
  body_template: "",
  header_names: [],
  settings: {},
  enabled: true,
  notify_new: true,
  notify_regression: false,
  environments: ["production", "staging"],
  min_level: "warning",
  telegram_buttons: true,
  last_success_at: null,
  last_error: null,
  last_error_at: null,
  created_at: "2026-10-15T08:00:00Z"
};

function values(changes: Partial<ChannelFormValues>): ChannelFormValues {
  return { ...initialChannelFormValues(null), name: "Ops", target: "-100", secret: "123:abc", ...changes };
}

test("editing starts from the stored channel with a blank secret", () => {
  assert.deepEqual(initialChannelFormValues(stored), {
    name: "Ops",
    kind: "telegram",
    target: "-100",
    secret: "",
    proxy: "",
    removeProxy: false,
    telegramButtons: true,
    enabled: true,
    notifyNew: true,
    notifyRegression: false,
    environments: "production, staging",
    minLevel: "warning",
    bodyTemplate: "",
    headers: [],
    botEmail: "",
    stream: "",
    topic: ""
  });
});

test("editing a webhook lists its stored headers with blank values", () => {
  const webhook: NotificationChannel = { ...stored, kind: "webhook", body_template: "{{json .Text}}", header_names: ["Authorization"] };

  const initial = initialChannelFormValues(webhook);

  assert.equal(initial.bodyTemplate, "{{json .Text}}");
  assert.deepEqual(initial.headers, [{ name: "Authorization", value: "", stored: true }]);
});

test("toChannelInput sends a webhook's template and headers, a blank stored header as null", () => {
  const input = toChannelInput(
    values({
      kind: "webhook",
      target: "https://hooks.example/x",
      secret: "",
      bodyTemplate: ' {"t": {{json .Issue.Title}}} ',
      headers: [
        { name: "Authorization", value: "", stored: true },
        { name: " X-Team ", value: " ops ", stored: false },
        { name: " ", value: "", stored: false }
      ]
    }),
    true
  );

  assert.equal(input.body_template, '{"t": {{json .Issue.Title}}}');
  assert.deepEqual(input.headers, [
    { name: "Authorization", value: null },
    { name: "X-Team", value: "ops" }
  ]);
  assert.equal("settings" in input, false);
});

test("toChannelInput sends Zulip's settings and leaves the secret out of URL-only kinds", () => {
  const zulip = toChannelInput(
    values({ kind: "zulip", target: "https://example.zulipchat.com", secret: "key", botEmail: " bot@x.zulipchat.com ", stream: " ops ", topic: " errors " }),
    false
  );
  assert.deepEqual(zulip.settings, { bot_email: "bot@x.zulipchat.com", stream: "ops", topic: "errors" });
  assert.equal("headers" in zulip, false);

  const slack = toChannelInput(values({ kind: "slack", target: "https://hooks.slack.com/x", secret: "" }), false);
  assert.equal("secret" in slack, false);
});

test("environments split on commas and newlines, trimmed and deduplicated", () => {
  assert.deepEqual(parseEnvironments(" production,staging\nproduction ,, \n"), ["production", "staging"]);
  assert.deepEqual(parseEnvironments("   "), []);
});

test("toChannelInput sends the secret on create, even blank, so the server can reject it", () => {
  assert.equal(toChannelInput(values({ secret: "" }), false).secret, "");
});

test("toChannelInput omits a blank secret on edit so the stored one is kept", () => {
  assert.equal("secret" in toChannelInput(values({ secret: "  " }), true), false);
  assert.equal(toChannelInput(values({ secret: " 999:new " }), true).secret, "999:new");
});

test("toChannelInput trims and maps every field to its wire name", () => {
  assert.deepEqual(toChannelInput(values({ name: " Ops ", target: " -100 ", environments: "prod" }), false), {
    name: "Ops",
    kind: "telegram",
    target: "-100",
    secret: "123:abc",
    enabled: true,
    notify_new: true,
    notify_regression: true,
    environments: ["prod"],
    min_level: "error",
    telegram_buttons: false
  });
});

test("toChannelInput sends a proxy only when set, and an empty one to remove it", () => {
  const cases: ReadonlyArray<[string, Partial<ChannelFormValues>, boolean, string | undefined]> = [
    ["blank on create", { proxy: " " }, false, undefined],
    ["blank on edit keeps the stored one", { proxy: "" }, true, undefined],
    ["a new proxy, trimmed", { proxy: " socks5://bot:pw@proxy.example.com:1080 " }, true, "socks5://bot:pw@proxy.example.com:1080"],
    ["removal wins over typed text", { proxy: "socks5://proxy.example.com:1080", removeProxy: true }, true, ""],
    ["never for a webhook", { kind: "webhook", target: "https://hooks.example/x", proxy: "socks5://proxy.example.com:1080" }, false, undefined]
  ];
  for (const [name, changes, isEditing, want] of cases) {
    const input = toChannelInput(values(changes), isEditing);
    assert.equal(input.proxy, want, name);
    assert.equal("proxy" in input, want !== undefined, name);
  }
});

const errorCases: ReadonlyArray<[string, ChannelFormValues, boolean, keyof ReturnType<typeof channelFormErrors>]> = [
  ["blank name", values({ name: " " }), false, "name"],
  ["no trigger", values({ notifyNew: false, notifyRegression: false }), false, "triggers"],
  ["telegram without chat", values({ target: "" }), false, "target"],
  ["telegram create without token", values({ secret: "" }), false, "secret"],
  ["an MTProto proxy link", values({ proxy: "tg://proxy?server=proxy.example.com&port=443&secret=abc" }), false, "proxy"],
  ["a proxy without a scheme", values({ proxy: "proxy.example.com:1080" }), false, "proxy"],
  ["webhook without a scheme", values({ kind: "webhook", target: "hooks.example/x" }), false, "target"],
  ["ntfy without a topic", values({ kind: "ntfy", target: "https://ntfy.sh/", secret: "" }), false, "target"],
  ["gotify create without token", values({ kind: "gotify", target: "https://gotify.example.com", secret: "" }), false, "secret"],
  ["zulip without a bot email", values({ kind: "zulip", target: "https://z.example", botEmail: "bot", stream: "ops" }), false, "zulip"],
  ["zulip without a stream", values({ kind: "zulip", target: "https://z.example", botEmail: "b@z", stream: " " }), false, "zulip"],
  [
    "a new header without a value",
    values({ kind: "webhook", target: "https://hooks.example/x", headers: [{ name: "X-A", value: "", stored: false }] }),
    false,
    "headers"
  ],
  [
    "a header value without a name",
    values({ kind: "webhook", target: "https://hooks.example/x", headers: [{ name: "", value: "1", stored: false }] }),
    false,
    "headers"
  ]
];

for (const [name, input, isEditing, field] of errorCases) {
  test(`channelFormErrors flags ${name}`, () => {
    const errors = channelFormErrors(input, isEditing);
    assert.notEqual(errors[field], null);
    assert.equal(hasChannelFormError(errors), true);
  });
}

test("channelFormErrors accepts a telegram edit without a new token and a valid webhook", () => {
  assert.equal(hasChannelFormError(channelFormErrors(values({ secret: "" }), true)), false);
  for (const proxy of ["socks5://bot:p@ss@proxy.example.com:1080", "socks5h://proxy:1080", "http://10.0.0.5:3128", "https://proxy.example.com/"]) {
    assert.equal(channelFormErrors(values({ proxy }), false).proxy, null, proxy);
  }
  assert.equal(hasChannelFormError(channelFormErrors(values({ kind: "webhook", target: "https://hooks.example/x", secret: "" }), false)), false);
  const accepted: ReadonlyArray<Partial<ChannelFormValues>> = [
    { kind: "slack", target: "https://hooks.slack.com/services/T/B/x", secret: "" },
    { kind: "ntfy", target: "https://ntfy.sh/faultline-alerts", secret: "" },
    { kind: "ntfy", target: "https://push.example.com/ntfy/alerts/", secret: "" },
    { kind: "zulip", target: "https://z.example", secret: "key", botEmail: "b@z.example", stream: "ops" },
    { kind: "webhook", target: "https://hooks.example/x", headers: [{ name: "Authorization", value: "", stored: true }] }
  ];
  for (const changes of accepted) {
    assert.equal(hasChannelFormError(channelFormErrors(values(changes), changes.kind === "webhook")), false, JSON.stringify(changes));
  }
});

test("channelHealth", () => {
  const cases: ReadonlyArray<[string, Partial<NotificationChannel>, ReturnType<typeof channelHealth>]> = [
    ["never delivered", {}, { state: "idle" }],
    ["delivered", { last_success_at: "2026-10-15T09:00:00Z" }, { state: "ok", at: "2026-10-15T09:00:00Z" }],
    [
      "failing with no success yet",
      { last_error: "webhook: HTTP 500", last_error_at: "2026-10-15T09:00:00Z" },
      { state: "failing", at: "2026-10-15T09:00:00Z", message: "webhook: HTTP 500" }
    ],
    [
      "an error newer than the last success",
      { last_success_at: "2026-10-15T09:00:00Z", last_error: "webhook: HTTP 500", last_error_at: "2026-10-15T10:00:00Z" },
      { state: "failing", at: "2026-10-15T10:00:00Z", message: "webhook: HTTP 500" }
    ],
    [
      "an error since recovered from",
      { last_success_at: "2026-10-15T11:00:00Z", last_error: "webhook: HTTP 500", last_error_at: "2026-10-15T10:00:00Z" },
      { state: "ok", at: "2026-10-15T11:00:00Z" }
    ]
  ];
  for (const [name, changes, want] of cases) {
    assert.deepEqual(channelHealth({ ...stored, ...changes }), want, name);
  }
});

test("toChannelInput sends the buttons choice for Telegram only", () => {
  const cases: Array<[string, Partial<ChannelFormValues>, boolean | undefined]> = [
    ["telegram with buttons", { telegramButtons: true }, true],
    ["telegram without buttons", { telegramButtons: false }, false],
    ["never for a webhook", { kind: "webhook", target: "https://hooks.example/x", telegramButtons: true }, undefined]
  ];
  for (const [name, changes, want] of cases) {
    assert.equal(toChannelInput(values(changes), false).telegram_buttons, want, name);
  }
});
