import type {
  NotificationChannel,
  NotificationChannelInput,
  NotificationChannelKind,
  NotificationLevel,
  NotificationMuteRule,
  NotificationTagFilter,
  NotificationThreshold
} from "../../api.ts";
import { toMuteRules } from "./muteRuleModel.ts";

export const NOTIFICATION_LEVELS: readonly NotificationLevel[] = ["debug", "info", "warning", "error", "fatal"];

export const MAX_THRESHOLD_COUNT = 100000;
export const MAX_THRESHOLD_WINDOW_MINUTES = 1440;

export interface ChannelSecretSpec {
  label: string;
  hint: string;
  /** The error shown when a required secret is missing on create; null when it is optional. */
  missing: string | null;
}

export interface ChannelKindSpec {
  label: string;
  targetLabel: string;
  targetPlaceholder: string;
  targetHint: string | undefined;
  /** null when the kind takes no secret: its URL is the credential. */
  secret: ChannelSecretSpec | null;
}

const WEBHOOK_URL_HINT = "Treat this URL as a password: anyone who has it can post to the channel.";

export const CHANNEL_KINDS: Record<NotificationChannelKind, ChannelKindSpec> = {
  telegram: {
    label: "Telegram",
    targetLabel: "Chat ID",
    targetPlaceholder: "-1001234567890",
    targetHint: "A numeric id such as -1001234567890, or @username for a public channel. Add the bot to the chat first.",
    secret: { label: "Bot token", hint: "Issued by @BotFather. Stored on the server and never shown again.", missing: "Enter the bot token from @BotFather." }
  },
  webhook: {
    label: "Webhook",
    targetLabel: "URL",
    targetPlaceholder: "https://hooks.example.com/faultline",
    targetHint: undefined,
    secret: {
      label: "Signing secret (optional)",
      hint: "Signs each request: X-Faultline-Signature is sha256= followed by the hex HMAC-SHA256 of the X-Faultline-Timestamp value, a dot, and the body.",
      missing: null
    }
  },
  slack: {
    label: "Slack",
    targetLabel: "Incoming webhook URL",
    targetPlaceholder: "https://hooks.slack.com/services/T000/B000/XXXX",
    targetHint: `From a Slack app's Incoming Webhooks page. Mattermost and Rocket.Chat accept the same format. ${WEBHOOK_URL_HINT}`,
    secret: null
  },
  discord: {
    label: "Discord",
    targetLabel: "Webhook URL",
    targetPlaceholder: "https://discord.com/api/webhooks/123/abc",
    targetHint: `Channel settings → Integrations → Webhooks. ${WEBHOOK_URL_HINT}`,
    secret: null
  },
  teams: {
    label: "Microsoft Teams",
    targetLabel: "Workflow URL",
    targetPlaceholder: "https://prod-00.westeurope.logic.azure.com/workflows/…",
    targetHint: `From the Teams workflow "Post to a channel when a webhook request is received". ${WEBHOOK_URL_HINT}`,
    secret: null
  },
  googlechat: {
    label: "Google Chat",
    targetLabel: "Webhook URL",
    targetPlaceholder: "https://chat.googleapis.com/v1/spaces/…/messages?key=…&token=…",
    targetHint: `Space → Apps & integrations → Webhooks. ${WEBHOOK_URL_HINT}`,
    secret: null
  },
  ntfy: {
    label: "ntfy",
    targetLabel: "Topic URL",
    targetPlaceholder: "https://ntfy.sh/my-faultline-alerts",
    targetHint: "The server and topic, as you would subscribe to it.",
    secret: { label: "Access token (optional)", hint: "For a protected topic: a tk_… token sent as a Bearer token.", missing: null }
  },
  gotify: {
    label: "Gotify",
    targetLabel: "Server URL",
    targetPlaceholder: "https://gotify.example.com",
    targetHint: undefined,
    secret: { label: "Application token", hint: "Apps → create an application → its token.", missing: "Enter the application token." }
  },
  zulip: {
    label: "Zulip",
    targetLabel: "Server URL",
    targetPlaceholder: "https://example.zulipchat.com",
    targetHint: undefined,
    secret: { label: "Bot API key", hint: "Personal settings → Bots → the bot's API key. An incoming webhook bot is enough.", missing: "Enter the bot's API key." }
  }
};

export const CHANNEL_KIND_ORDER = Object.keys(CHANNEL_KINDS) as NotificationChannelKind[];

/** A header row. A stored row left with a blank value keeps the value on the server. */
export interface HeaderRow {
  name: string;
  value: string;
  stored: boolean;
}

export const TEMPLATE_VARIABLES =
  ".Event .Trigger .Headline .DeliveryID .SentAt .Project.Slug .Project.Name .Project.Emoji .Issue.ID .Issue.Title .Issue.Culprit .Issue.Level .Issue.URL .Environment .EventID .Threshold.Count .Threshold.WindowMinutes .Release .Text";

export interface ChannelFormValues {
  name: string;
  kind: NotificationChannelKind;
  target: string;
  /** Blank on edit means "keep the stored secret". */
  secret: string;
  /** Telegram only. Blank on edit means "keep the stored proxy" unless removeProxy is set. */
  proxy: string;
  removeProxy: boolean;
  /** Telegram only. */
  telegramButtons: boolean;
  enabled: boolean;
  notifyNew: boolean;
  notifyRegression: boolean;
  notifyResolved: boolean;
  notifyIgnored: boolean;
  notifyUnresolved: boolean;
  notifyRelease: boolean;
  notifySpike: boolean;
  notifyThreshold: boolean;
  /** Kept as typed so a half-edited number is not reset; parsed on submit. */
  thresholdCount: string;
  thresholdWindowMinutes: string;
  /** Comma- or newline-separated; blank means every environment. */
  environments: string;
  minLevel: NotificationLevel;
  /** Webhook only. Blank sends the fixed JSON payload. */
  bodyTemplate: string;
  /** Webhook only. */
  headers: HeaderRow[];
  /** Zulip only. */
  botEmail: string;
  stream: string;
  topic: string;
  /** Rows left blank are dropped on submit. */
  muteRules: NotificationMuteRule[];
  /** Rows left blank are dropped on submit. */
  tagFilters: NotificationTagFilter[];
  /** Instance channels only. */
  allProjects: boolean;
  projects: string[];
}

export interface ChannelFormErrors {
  name: string | null;
  target: string | null;
  secret: string | null;
  proxy: string | null;
  triggers: string | null;
  threshold: string | null;
  headers: string | null;
  zulip: string | null;
  tagFilters: string | null;
  projects: string | null;
}

export const NO_CHANNEL_FORM_ERRORS: ChannelFormErrors = {
  name: null,
  target: null,
  secret: null,
  proxy: null,
  triggers: null,
  threshold: null,
  headers: null,
  zulip: null,
  tagFilters: null,
  projects: null
};

const PROXY_URL = /^(https?|socks5h?):\/\/[^/\s?#]+\/?$/i;

const DEFAULT_THRESHOLD: NotificationThreshold = { count: 100, window_minutes: 10 };

export function initialChannelFormValues(channel: NotificationChannel | null): ChannelFormValues {
  if (channel === null) {
    return {
      name: "",
      kind: "telegram",
      target: "",
      secret: "",
      proxy: "",
      removeProxy: false,
      telegramButtons: false,
      enabled: true,
      notifyNew: true,
      notifyRegression: true,
      notifyResolved: false,
      notifyIgnored: false,
      notifyUnresolved: false,
      notifyRelease: false,
      notifySpike: true,
      notifyThreshold: false,
      thresholdCount: DEFAULT_THRESHOLD.count.toString(),
      thresholdWindowMinutes: DEFAULT_THRESHOLD.window_minutes.toString(),
      environments: "",
      minLevel: "error",
      bodyTemplate: "",
      headers: [],
      botEmail: "",
      stream: "",
      topic: "Faultline",
      muteRules: [],
      tagFilters: [],
      allProjects: true,
      projects: []
    };
  }
  return {
    name: channel.name,
    kind: channel.kind,
    target: channel.target,
    secret: "",
    proxy: "",
    removeProxy: false,
    telegramButtons: channel.telegram_buttons,
    enabled: channel.enabled,
    notifyNew: channel.notify_new,
    notifyRegression: channel.notify_regression,
    notifyResolved: channel.notify_resolved,
    notifyIgnored: channel.notify_ignored,
    notifyUnresolved: channel.notify_unresolved,
    notifyRelease: channel.notify_release,
    notifySpike: channel.notify_spike,
    notifyThreshold: channel.threshold !== null,
    thresholdCount: (channel.threshold ?? DEFAULT_THRESHOLD).count.toString(),
    thresholdWindowMinutes: (channel.threshold ?? DEFAULT_THRESHOLD).window_minutes.toString(),
    environments: channel.environments.join(", "),
    minLevel: channel.min_level,
    bodyTemplate: channel.body_template,
    headers: channel.header_names.map((name) => ({ name, value: "", stored: true })),
    botEmail: channel.settings.bot_email ?? "",
    stream: channel.settings.stream ?? "",
    topic: channel.settings.topic ?? "",
    muteRules: channel.mute_rules,
    tagFilters: channel.tag_filters,
    allProjects: channel.all_projects,
    projects: channel.projects
  };
}

export function parseEnvironments(text: string): string[] {
  const environments: string[] = [];
  for (const part of text.split(/[,\n]/)) {
    const environment = part.trim();
    if (environment !== "" && !environments.includes(environment)) {
      environments.push(environment);
    }
  }
  return environments;
}

/**
 * Catches what the person can fix before a round trip. The server validates
 * everything again and its message is shown as-is, so these checks only need
 * to cover the common slips, not every rule.
 */
export function channelFormErrors(values: ChannelFormValues, isEditing: boolean, instance = false): ChannelFormErrors {
  const errors: ChannelFormErrors = { ...NO_CHANNEL_FORM_ERRORS };
  if (values.name.trim() === "") {
    errors.name = "Give the channel a name.";
  }
  const triggers = [
    values.notifyNew,
    values.notifyRegression,
    values.notifyThreshold,
    values.notifyResolved,
    values.notifyIgnored,
    values.notifyUnresolved,
    values.notifyRelease,
    values.notifySpike
  ];
  if (!triggers.includes(true)) {
    errors.triggers = "Choose at least one thing to notify about.";
  }
  if (values.notifyThreshold) {
    errors.threshold = thresholdError(values);
  }
  const target = values.target.trim();
  const spec = CHANNEL_KINDS[values.kind];
  if (values.kind === "telegram") {
    if (target === "") {
      errors.target = "Enter the chat id or @channel username.";
    }
    const proxy = values.proxy.trim();
    if (!values.removeProxy && proxy !== "" && !PROXY_URL.test(proxy)) {
      errors.proxy = "Enter a URL such as socks5://user:password@host:1080 (http, https, socks5 or socks5h).";
    }
  } else if (!HTTP_URL.test(target)) {
    errors.target = "Enter an http:// or https:// URL.";
  } else if (values.kind === "ntfy" && !NTFY_TOPIC_URL.test(target)) {
    errors.target = "Enter the topic URL, such as https://ntfy.sh/my-alerts.";
  }
  const missingSecret = spec.secret?.missing ?? null;
  if (missingSecret !== null && !isEditing && values.secret.trim() === "") {
    errors.secret = missingSecret;
  }
  if (values.kind === "webhook") {
    errors.headers = headerRowsError(values.headers);
  }
  if (values.kind === "zulip") {
    errors.zulip = zulipError(values);
  }
  errors.tagFilters = tagFiltersError(values.tagFilters);
  if (instance && !values.allProjects && values.projects.length === 0) {
    errors.projects = "Choose at least one project, or all of them.";
  }
  return errors;
}

const HTTP_URL = /^https?:\/\/[^/\s]+/i;
const NTFY_TOPIC_URL = /^https?:\/\/[^/\s]+(\/[^/\s?#]+)*\/[-\w]+\/?$/i;

function parseWholeNumber(text: string): number | null {
  const trimmed = text.trim();
  return /^\d+$/.test(trimmed) ? Number(trimmed) : null;
}

function thresholdError(values: ChannelFormValues): string | null {
  const count = parseWholeNumber(values.thresholdCount);
  if (count === null || count < 1 || count > MAX_THRESHOLD_COUNT) {
    return `Enter a number of events from 1 to ${MAX_THRESHOLD_COUNT}.`;
  }
  const window = parseWholeNumber(values.thresholdWindowMinutes);
  if (window === null || window < 1 || window > MAX_THRESHOLD_WINDOW_MINUTES) {
    return `Enter a window from 1 to ${MAX_THRESHOLD_WINDOW_MINUTES} minutes.`;
  }
  return null;
}

function headerRowsError(rows: readonly HeaderRow[]): string | null {
  for (const row of rows) {
    const name = row.name.trim();
    if (name === "" && row.value.trim() !== "") {
      return "Name every header that has a value.";
    }
    if (name !== "" && !row.stored && row.value.trim() === "") {
      return `Enter a value for ${name}.`;
    }
  }
  return null;
}

function tagFiltersError(rows: readonly NotificationTagFilter[]): string | null {
  const halfFilled = rows.some((row) => (row.key.trim() === "") !== (row.value.trim() === ""));
  return halfFilled ? "Give every tag filter both a key and a value." : null;
}

export function toTagFilters(rows: readonly NotificationTagFilter[]): NotificationTagFilter[] {
  return rows.map((row) => ({ key: row.key.trim(), value: row.value.trim() })).filter((row) => row.key !== "" && row.value !== "");
}

function zulipError(values: ChannelFormValues): string | null {
  if (!values.botEmail.includes("@")) {
    return "Enter the bot's email address.";
  }
  if (values.stream.trim() === "" || values.topic.trim() === "") {
    return "Enter the stream and the topic to post to.";
  }
  return null;
}

export function hasChannelFormError(errors: ChannelFormErrors): boolean {
  return Object.values(errors).some((error) => error !== null);
}

/**
 * Leaves `secret` and `proxy` out when blank, so on edit the server keeps the
 * stored ones, and sends a stored header left blank as null for the same reason.
 */
export function toChannelInput(values: ChannelFormValues, isEditing: boolean, instance = false): NotificationChannelInput {
  const input: NotificationChannelInput = {
    name: values.name.trim(),
    kind: values.kind,
    target: values.target.trim(),
    enabled: values.enabled,
    notify_new: values.notifyNew,
    notify_regression: values.notifyRegression,
    notify_resolved: values.notifyResolved,
    notify_ignored: values.notifyIgnored,
    notify_unresolved: values.notifyUnresolved,
    notify_release: values.notifyRelease,
    notify_spike: values.notifySpike,
    threshold: values.notifyThreshold
      ? { count: Number(values.thresholdCount.trim()), window_minutes: Number(values.thresholdWindowMinutes.trim()) }
      : null,
    environments: parseEnvironments(values.environments),
    min_level: values.minLevel,
    mute_rules: toMuteRules(values.muteRules),
    tag_filters: toTagFilters(values.tagFilters)
  };
  if (instance) {
    input.all_projects = values.allProjects;
    input.projects = values.allProjects ? [] : values.projects;
  }
  const secret = values.secret.trim();
  if (CHANNEL_KINDS[values.kind].secret !== null && (secret !== "" || !isEditing)) {
    input.secret = secret;
  }
  const proxy = values.proxy.trim();
  if (values.kind === "telegram" && values.removeProxy) {
    input.proxy = "";
  } else if (values.kind === "telegram" && proxy !== "") {
    input.proxy = proxy;
  }
  if (values.kind === "telegram") {
    input.telegram_buttons = values.telegramButtons;
  }
  if (values.kind === "webhook") {
    input.body_template = values.bodyTemplate.trim();
    input.headers = values.headers
      .filter((row) => row.name.trim() !== "")
      .map((row) => {
        const value = row.value.trim();
        return { name: row.name.trim(), value: row.stored && value === "" ? null : value };
      });
  }
  if (values.kind === "zulip") {
    input.settings = { bot_email: values.botEmail.trim(), stream: values.stream.trim(), topic: values.topic.trim() };
  }
  return input;
}

function plural(count: number, noun: string): string {
  return `${count} ${noun}${count === 1 ? "" : "s"}`;
}

export function describeThreshold(threshold: NotificationThreshold): string {
  return `${plural(threshold.count, "event")} in ${plural(threshold.window_minutes, "minute")}`;
}

/** "New issues, regressions and 100 events in 10 minutes". */
export function describeTriggers(channel: NotificationChannel): string {
  const triggers = [
    channel.notify_new ? "new issues" : null,
    channel.notify_regression ? "regressions" : null,
    channel.threshold !== null ? describeThreshold(channel.threshold) : null,
    channel.notify_resolved ? "resolves" : null,
    channel.notify_ignored ? "ignores" : null,
    channel.notify_unresolved ? "reopens" : null,
    channel.notify_release ? "new releases" : null,
    channel.notify_spike ? "event spikes" : null
  ].filter((trigger) => trigger !== null);
  const text = triggers.length > 1 ? `${triggers.slice(0, -1).join(", ")} and ${triggers.at(-1)}` : (triggers[0] ?? "");
  return `${text.charAt(0).toUpperCase()}${text.slice(1)}`;
}

/** "All projects", the listed slugs, or null for a project's own channel. */
export function describeProjects(channel: NotificationChannel): string | null {
  if (channel.all_projects) {
    return "All projects";
  }
  return channel.projects.length > 0 ? channel.projects.join(", ") : null;
}

export type ChannelHealth =
  | { state: "idle" }
  | { state: "ok"; at: string }
  | { state: "failing"; at: string; message: string };

/**
 * The latest delivery outcome. An error newer than the last success means the
 * channel is currently failing; one older than it was recovered from.
 */
export function channelHealth(channel: NotificationChannel): ChannelHealth {
  const errorAt = channel.last_error_at;
  const successAt = channel.last_success_at;
  if (channel.last_error !== null && errorAt !== null && (successAt === null || Date.parse(errorAt) > Date.parse(successAt))) {
    return { state: "failing", at: errorAt, message: channel.last_error };
  }
  if (successAt !== null) {
    return { state: "ok", at: successAt };
  }
  return { state: "idle" };
}
