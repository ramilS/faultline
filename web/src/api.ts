export interface Project {
  icon_emoji?: string;
  icon_image?: string;
  id: number;
  slug: string;
  name: string;
  platform: string;
  source_link_template: string;
  source_stack_root: string;
  source_root: string;
  /** Browser origins ingest accepts; empty accepts every origin. */
  allowed_domains: string[];
  /** Events a minute across all keys; null means no project-wide limit. */
  event_rate_limit_per_minute: number | null;
  created_at: string;
}

export type SourceLinkSetting = Pick<Project, "source_link_template" | "source_stack_root" | "source_root">;

export interface Key {
  id: number;
  project_id: number;
  public_key: string;
  rate_limit_rps: number;
  rate_limit_burst: number;
  revoked_at: string | null;
}

// ArtifactToken is the per-project credential sentry-cli and the Gradle plugin
// present when uploading source maps and ProGuard mappings. Listing carries
// only a prefix; the raw value exists solely in CreatedArtifactToken.
export interface ArtifactToken {
  id: number;
  project_id: number;
  name: string;
  token_prefix: string;
  created_at: string;
  last_used_at: string | null;
  revoked_at: string | null;
}

// CreatedArtifactToken is the only shape that carries a raw artifact token,
// returned once at creation and never retrievable again.
export interface CreatedArtifactToken {
  token: ArtifactToken;
  raw_token: string;
}

export type ArtifactType = "source_map" | "proguard_mapping" | "native_debug_file";

interface ArtifactBase {
  id: number;
  type: ArtifactType;
  size_bytes: number;
  uploaded_at: string;
  last_used_at: string | null;
  /** Releases a source map was uploaded for, or whose crashes used the file. */
  releases: string[];
}

export interface SourceMapArtifact extends ArtifactBase {
  type: "source_map";
  content_sha256: string;
  references: Array<{ release?: string; generated_path?: string; debug_id?: string }>;
}

export interface ProguardMappingArtifact extends ArtifactBase {
  type: "proguard_mapping";
  mapping_uuid: string;
}

export interface NativeDebugFileArtifact extends ArtifactBase {
  type: "native_debug_file";
  content_sha256: string;
  references: Array<{ debug_id: string; cpu_name: string }>;
}

export type ProjectArtifact = SourceMapArtifact | ProguardMappingArtifact | NativeDebugFileArtifact;

export interface ArtifactPage {
  artifacts: ProjectArtifact[];
  next_cursor: string | null;
}

export interface ListArtifactsOptions {
  type?: ArtifactType;
  limit?: number;
  cursor?: string;
}

export interface CreateProjectInput {
  icon_emoji?: string;
  icon_image?: string;
  slug: string;
  name: string;
  platform: string;
}

/** The slug is not editable: it is the project's address in URLs and upload paths. */
export interface UpdateProjectInput {
  icon_emoji?: string;
  icon_image?: string;
  name: string;
  platform: string;
}

export interface CreateKeyInput {
  rate_limit_rps: number;
  rate_limit_burst: number;
}

// CreatedKey is the only shape that carries raw key material, returned once at
// creation. The persisted Key type deliberately has no raw field, so listings
// can never expose it.
export interface CreatedKey {
  key: Key;
  raw_key: string;
}

export type IssueStatus = "unresolved" | "resolved" | "ignored";
export type IssueLevel = "fatal" | "error" | "warning" | "info" | "debug";
export type IssueSort = "last_seen" | "times_seen" | "first_seen" | "users_seen";
export type StatsPeriod = "24h" | "14d" | "90d";
// The issue list's trailing window, distinct from StatsPeriod above: that one
// names the fixed set the per-issue sparkline endpoint accepts, this one names
// the wider set (adds 7d/30d) the list endpoint's statsPeriod parameter accepts.
export type WindowPeriod = "24h" | "7d" | "14d" | "30d" | "90d";

export interface Assignee {
  id: number;
  name: string;
  email: string;
}

export interface IssueSummary {
  id: number;
  project_slug: string;
  fingerprint: string;
  title: string;
  culprit: string;
  /** The custom title when renamed, else the symbolicated one, else "". */
  display_title: string;
  display_culprit: string;
  /** The title a user gave the issue; "" when not renamed. */
  custom_title: string;
  level: string;
  status: IssueStatus;
  assignee: Assignee | null;
  times_seen: number;
  // Past ingest.MaxUsersPerIssue (10 000) this is a floor, not an exact
  // count: the server stops recording new identities once the cap is hit,
  // so a client rendering this value should treat it as "at least" past
  // that point. See internal/api/issues.go's issueResponse.UsersSeen.
  users_seen: number;
  first_seen: string;
  last_seen: string;
  // A windowed list request (any statsPeriod or absolute range) populates
  // counts/period_count and omits the legacy pair; a windowless one is the
  // opposite. Exactly one of the two shapes is present on any given summary.
  counts?: number[];
  period_count?: number;
  counts_24h?: number[];
  counts_14d?: number[];
  /** What an ignored issue comes back on; null when not ignored, or ignored forever. */
  ignore_until: IgnoreUntil | null;
  /** The version a resolved issue is fixed in; null when open or when none was named. */
  resolved_in_release: string | null;
}

export type IgnoreUntil =
  | { kind: "duration"; until: string; count: null; so_far: null }
  | { kind: "events" | "users"; until: null; count: number; so_far: number };

export type IgnoreDuration = "1h" | "24h" | "7d" | "30d";
export type IgnoreCount = 10 | 100 | 1000;

/** The one condition an Ignore can carry. Omitting it ignores forever. */
export type IgnoreCondition = { duration: IgnoreDuration } | { events: IgnoreCount } | { users: IgnoreCount };

export interface ListedIssue extends IssueSummary {
  /** Never opened by the caller, or an open issue with an event since they last opened it. */
  unseen: boolean;
}

export interface TagValue {
  value: string;
  times_seen: number;
  first_seen: string;
  last_seen: string;
}

export interface TagFacet {
  key: string;
  values: TagValue[];
}

// TagKeyFacet is a project's tag vocabulary, one entry per key — the filter
// bar's key picker. TagValue (above) is reused for that key's values, since
// GET /tags/{key}/values returns the identical shape as an issue's own facets.
export interface TagKeyFacet {
  key: string;
  value_count: number;
  times_seen: number;
}

export interface IssueDetail {
  issue: IssueSummary;
  environments: string[];
  releases: string[];
  tags: TagFacet[];
  /** Set while the issue is open because a resolved issue came back; null otherwise. */
  regression: Regression | null;
}

export interface Regression {
  /** RFC3339 timestamp of the event that brought the issue back. */
  at: string;
  /** That event's release, or null when it named none. */
  release: string | null;
  /** The version the issue had been resolved in, or null. */
  resolved_in_release: string | null;
}

// AffectedUser is one row of the issue's users facet. `key` names which of
// the envelope's four identity fields was counted for this row — precedence
// is id > email > username > ip (internal/ingest/sentry_user.go) — so
// rendering it alongside `value` is what makes an aggregate count honest
// about what was actually counted.
export interface AffectedUser {
  key: "id" | "email" | "username" | "ip";
  value: string;
  times_seen: number;
  last_seen: string;
}

// IssueUsersFacet mirrors internal/api/users_facet.go's issueUsersResponse.
// `total` is the issue's distinct-identity count (a floor once `saturated`),
// read independently of `users` — a concurrent ingest flush can make the
// two individually correct but not arithmetically consistent, so a caller
// must never subtract one from the other. `saturated` is derived
// server-side from `total` against ingest.MaxUsersPerIssue; the frontend
// never hardcodes that cap itself.
export interface IssueUsersFacet {
  users: AffectedUser[];
  total: number;
  saturated: boolean;
}

// UserFeedback mirrors internal/api/feedback.go's feedbackResponse. `source`
// is the envelope item it came from: "feedback" (the User Feedback API) or
// the legacy "user_report".
export interface UserFeedback {
  id: string;
  event_id: string | null;
  issue_id: number | null;
  received_at: string;
  source: "feedback" | "user_report";
  name: string | null;
  contact_email: string | null;
  message: string;
  url: string | null;
  environment: string | null;
  release: string | null;
}

export interface UserFeedbackPage {
  feedback: UserFeedback[];
  total: number;
}

export interface ChangePerson {
  id: number;
  name: string;
  kind: "human" | "agent";
}

export interface ChangedStatus {
  status: IssueStatus;
  resolved_in_release: string | null;
  ignore_until: { kind: "duration"; until: string; count: null } | { kind: "events" | "users"; until: null; count: number } | null;
}

interface IssueChangeOf<Kind extends string, Before, After = Before> {
  id: number;
  /** The issue itself, or one that was merged into it. */
  issue_id: number;
  kind: Kind;
  /** Null once the account is gone. */
  author: ChangePerson | null;
  source: "dashboard" | "mcp" | "telegram";
  api_token_id: number | null;
  oauth_grant_id: number | null;
  created_at: string;
  before: Before;
  after: After;
}

export type IssueChange =
  | IssueChangeOf<"status", ChangedStatus>
  | IssueChangeOf<"title", { title: string }>
  | IssueChangeOf<"assignee", { assignee: ChangePerson | null }>
  | IssueChangeOf<"merge", null, { merged_issue_id: number }>;

export interface IssueChangesPage {
  changes: IssueChange[];
  /** Pass it back to read the older changes; null on the last page. */
  next_before: number | null;
}

export interface EventSummary {
  event_id: string;
  timestamp: string;
  received_at: string;
  level: string;
  environment: string;
  release: string | null;
  message: string;
}

/**
 * Which end of an issue's event stream to page from. The server defaults to
 * `newest`; `oldest` pages forward from the first occurrence.
 */
export type EventOrder = "newest" | "oldest";

export interface ListIssueEventsOptions {
  /** Only valid under the `order` that produced it — the two are not interchangeable. */
  cursor?: string;
  order?: EventOrder;
  /** Exact match against the event's recorded environment. Omitted (or "") means every environment. */
  environment?: string;
  /**
   * Absolute RFC3339 bounds only — no `statsPeriod` field. The event pager
   * walks a cursor across several requests, and the server resolves a
   * trailing window against wall-clock `now()` on every request (see
   * `internal/api/issues.go`'s `parseEventWindow`), so sending a relative
   * period here would let the window slide forward mid-walk and drop events
   * the walk had not yet reached. `eventWindow.ts` resolves the picker's
   * relative choice to a frozen `start`/`end` pair once, at pick time.
   */
  start?: string;
  end?: string;
}

export interface SymbolicatedPosition {
  function: string;
  filename: string;
  line: number;
  column: number;
  in_app: boolean;
}

export interface SourceContextLine {
  line: number;
  text: string;
  focus: boolean;
}

export interface SymbolicatedFrame {
  generated: SymbolicatedPosition;
  original: SymbolicatedPosition | null;
  context: SourceContextLine[];
  vars: Record<string, unknown> | null;
}

export interface SymbolicatedException {
  type: string;
  value: string;
  frames: SymbolicatedFrame[];
  cause: SymbolicatedException | null;
}

export interface EventDetail extends EventSummary {
  request_id: string | null;
  payload: unknown;
  symbolicated_exception: SymbolicatedException | null;
}

export interface Span {
  span_id: string;
  parent_span_id: string | null;
  name: string;
  start_time: string;
  duration_ms: number;
  status: string;
  attributes: unknown;
}

export interface Bucket {
  bucket: string;
  count: number;
}

export interface IssueFilters {
  statuses?: IssueStatus[];
  levels?: IssueLevel[];
  // "me", "none", or an email — see internal/api/issues.go's assigned handling.
  assigned?: string;
  environments?: string[];
  releases?: string[];
  // "key:value" pairs; negation and wildcard escaping already applied.
  tags?: string[];
  statsPeriod?: WindowPeriod;
  start?: string;
  end?: string;
  query?: string;
  sort?: IssueSort;
  limit?: number;
  cursor?: string;
  unseen?: boolean;
}

export interface DeletedMatchingIssues {
  deleted: number;
  has_more: boolean;
}

function issueFilterQuery(filters: IssueFilters): URLSearchParams {
  const query = new URLSearchParams();
  for (const status of filters.statuses ?? []) query.append("status", status);
  for (const level of filters.levels ?? []) query.append("level", level);
  if (filters.assigned) query.set("assigned", filters.assigned);
  for (const environment of filters.environments ?? []) query.append("environment", environment);
  for (const release of filters.releases ?? []) query.append("release", release);
  for (const tag of filters.tags ?? []) query.append("tag", tag);
  if (filters.statsPeriod) query.set("statsPeriod", filters.statsPeriod);
  if (filters.start) query.set("start", filters.start);
  if (filters.end) query.set("end", filters.end);
  if (filters.query) query.set("query", filters.query);
  if (filters.unseen) query.set("unseen", "true");
  return query;
}

export interface IssuePage {
  issues: ListedIssue[];
  next_cursor: string | null;
}

export interface IssueChanges {
  status?: IssueStatus;
  assignee_id?: number | null;
  /** Only with status "ignored". */
  ignore_until?: IgnoreCondition;
  /** Only with status "resolved": a version such as 0.5.2. */
  resolved_in_release?: string;
  /** "" resets the issue to its computed title. */
  title?: string;
}

export interface ScrubRule {
  name: string;
  description?: string;
  pattern: string;
  replacement: string;
  after_built_ins?: boolean;
}

export interface DataScrubbing {
  enabled: boolean;
  extra_fields: string[];
  safe_fields: string[];
  rules: ScrubRule[];
}

export interface DataScrubbingView extends DataScrubbing {
  default_fields: string[];
  has_events: boolean;
}

export type InboundFilterPresetId = "script_error" | "browser_extensions" | "crawlers";
export type InboundFilterKind = "error_type" | "message" | "release" | "user_agent" | "environment";
export type InboundFilterMode = "glob" | "regex";

export interface InboundFilterDrops {
  dropped: number;
  last_dropped_at: string | null;
}

export interface InboundFilterPreset extends InboundFilterDrops {
  id: InboundFilterPresetId;
  name: string;
  description: string;
  enabled: boolean;
}

/** An id is assigned by the server on save; a new rule is sent without one. */
export interface InboundFilterRuleInput {
  id?: string;
  kind: InboundFilterKind;
  mode: InboundFilterMode;
  pattern: string;
}

export interface InboundFilterRule extends InboundFilterRuleInput, InboundFilterDrops {
  id: string;
}

export interface InboundFilters {
  presets: InboundFilterPreset[];
  rules: InboundFilterRule[];
}

export interface SpikeProtectionSettings {
  enabled: boolean;
  multiplier: number;
  floor_per_hour: number;
}

export interface SpikeProtectionInput {
  enabled: boolean | null;
  multiplier: number | null;
  floor_per_hour: number | null;
}

export interface Spike {
  started_at: string;
  last_dropped_at: string;
  ended_at: string | null;
  active: boolean;
  dropped: number;
  limit_per_hour: number;
  baseline_per_hour: number | null;
}

export interface SpikeProtection extends SpikeProtectionInput {
  defaults: SpikeProtectionSettings;
  effective: SpikeProtectionSettings;
  baseline_per_hour: number | null;
  limit_per_hour: number;
  events_last_hour: number;
  spikes: Spike[];
}

export interface InboundFiltersInput {
  presets: InboundFilterPresetId[];
  rules: InboundFilterRuleInput[];
}

export interface GlobalScrubbing {
  rules: ScrubRule[];
}

export interface GlobalScrubbingView extends GlobalScrubbing {
  default_fields: string[];
}

export interface ScrubPreviewSegment {
  text: string;
  redacted: boolean;
}

export interface ScrubPreview {
  scrubbed: string;
  segments: ScrubPreviewSegment[];
}

export type ScrubPreviewSource = { sample: string } | { latest_event: true };

export type NotificationChannelKind =
  | "telegram"
  | "webhook"
  | "slack"
  | "discord"
  | "teams"
  | "googlechat"
  | "ntfy"
  | "gotify"
  | "zulip";

/** Zulip only: the bot and where it posts. Empty for every other kind. */
export interface NotificationChannelSettings {
  bot_email?: string;
  stream?: string;
  topic?: string;
}

/** A webhook header to save; a null value keeps the value stored under the same name. */
export interface NotificationHeaderInput {
  name: string;
  value: string | null;
}

export type NotificationLevel = "debug" | "info" | "warning" | "error" | "fatal";

/** A frequency alert: `count` events of one issue within `window_minutes`, at most once per issue per window. */
export interface NotificationThreshold {
  count: number;
  window_minutes: number;
}

export type NotificationMuteField = "title" | "culprit" | "exception_type";

/** Silences notifications about issues whose field matches `pattern`, an RE2 regular expression searched anywhere in it. */
export interface NotificationMuteRule {
  field: NotificationMuteField;
  pattern: string;
}

/** Accepts an event whose tag `key` has a value matching `value`, where `*` stands for any run of characters. */
export interface NotificationTagFilter {
  key: string;
  value: string;
}

/**
 * A destination for a project's new-issue, regression and frequency alerts. The secret
 * (bot token, signing key, access token or API key) and webhook header values
 * are write-only: the server only says whether a secret is set and names the
 * headers.
 */
export interface NotificationChannel {
  id: number;
  name: string;
  kind: NotificationChannelKind;
  /** A Telegram chat id or @username, or the URL the kind posts to. */
  target: string;
  has_secret: boolean;
  /** Telegram only: the proxy URL with its password masked, or null for a direct connection. */
  proxy: string | null;
  /** Webhook only: the Go text/template the body is rendered from, or "" for the fixed JSON payload. */
  body_template: string;
  /** Webhook only: the custom headers' names; their values are never returned. */
  header_names: string[];
  settings: NotificationChannelSettings;
  enabled: boolean;
  notify_new: boolean;
  notify_regression: boolean;
  /** Someone resolved, ignored or reopened the issue, from the dashboard, MCP or a Telegram button. */
  notify_resolved: boolean;
  notify_ignored: boolean;
  notify_unresolved: boolean;
  /** The first event of a release new to the project. */
  notify_release: boolean;
  notify_spike: boolean;
  threshold: NotificationThreshold | null;
  /** Empty means every environment. */
  environments: string[];
  min_level: NotificationLevel;
  /** Telegram only: Resolve and Ignore buttons under each message. */
  telegram_buttons: boolean;
  mute_rules: NotificationMuteRule[];
  /** Every filter must match the event that triggered the notification. */
  tag_filters: NotificationTagFilter[];
  /** Instance channels only: every project, or the slugs in `projects`. A project's own channel has false and []. */
  all_projects: boolean;
  projects: string[];
  last_success_at: string | null;
  last_error: string | null;
  last_error_at: string | null;
  created_at: string;
}

/**
 * Create or full update. Omitting `secret`, `proxy` or `headers` on update
 * keeps the stored one, and an empty `proxy` removes it; `kind` cannot change
 * after creation.
 */
export interface NotificationChannelInput {
  name: string;
  kind: NotificationChannelKind;
  target: string;
  secret?: string;
  proxy?: string;
  body_template?: string;
  headers?: NotificationHeaderInput[];
  settings?: NotificationChannelSettings;
  enabled: boolean;
  notify_new: boolean;
  notify_regression: boolean;
  /** Omitted means off. */
  notify_resolved?: boolean;
  notify_ignored?: boolean;
  notify_unresolved?: boolean;
  notify_release?: boolean;
  notify_spike?: boolean;
  /** null or omitted means no frequency alert. */
  threshold?: NotificationThreshold | null;
  environments: string[];
  min_level: NotificationLevel;
  telegram_buttons?: boolean;
  /** Omitted means none. */
  mute_rules?: NotificationMuteRule[];
  /** Omitted means none. */
  tag_filters?: NotificationTagFilter[];
  /** Instance channels only: exactly one of all_projects and a non-empty projects list. */
  all_projects?: boolean;
  projects?: string[];
}

/** A project slug, or null for the instance-wide channels. */
export type NotificationScope = string | null;

export type NotificationAttemptOutcome = "sent" | "retried" | "abandoned" | "test_failed";

/** One entry of a channel's delivery log. `response_body` is at most 2 KiB, with the channel's secrets blanked. */
export interface NotificationAttempt {
  id: number;
  attempted_at: string;
  /** The webhook event name: issue.new, …, release.new, or issue.test for a test message. */
  event: string;
  issue_id: number | null;
  attempt: number;
  /** null when no reply arrived. */
  status_code: number | null;
  response_body: string;
  error: string | null;
  outcome: NotificationAttemptOutcome;
}

export type TrackerKind = "linear" | "github" | "gitlab" | "jira" | "youtrack" | "http";

/** Custom trackers only: a lucide icon name and a #rrggbb color. */
export interface TrackerIconSetting {
  name?: string;
  color?: string;
}

/** Each kind uses a few of these; the server drops the rest. */
export interface TrackerSettings {
  team?: string;
  repository?: string;
  project?: string;
  issue_type?: string;
  email?: string;
  labels?: string[];
  method?: string;
  id_pointer?: string;
  url_pointer?: string;
  url_template?: string;
  icon?: TrackerIconSetting;
}

/** An issue tracker tasks can be created in. The token and the header values are write-only. */
export interface TrackerIntegration {
  id: number;
  name: string;
  kind: TrackerKind;
  target: string;
  has_secret: boolean;
  header_names: string[];
  body_template: string;
  settings: TrackerSettings;
  enabled: boolean;
  /** Instance integrations only: every project, or the slugs in `projects`. */
  all_projects: boolean;
  projects: string[];
  created_at: string;
}

/** Create or full update. Omitting `secret` or `headers` on update keeps the stored one; `kind` cannot change. */
export interface TrackerIntegrationInput {
  name: string;
  kind: TrackerKind;
  target: string;
  secret?: string;
  headers?: NotificationHeaderInput[];
  body_template?: string;
  settings: TrackerSettings;
  enabled: boolean;
  all_projects?: boolean;
  projects?: string[];
}

export interface TrackerPreview {
  method: string;
  url: string;
  body: string;
}

/** A task of an issue. `kind` and `integration_name` are empty when no integration stands behind it. */
export interface TrackerLink {
  id: number;
  integration_id: number | null;
  integration_name: string;
  kind: TrackerKind | "";
  icon: TrackerIconSetting;
  external_id: string;
  external_url: string;
  state: "pending" | "linked";
  /** A pending link whose creation was interrupted: the task may exist. */
  stale: boolean;
  /** Came with a merged issue: the issue can still get a task of its own in that tracker. */
  merged: boolean;
  created_at: string;
}

export interface TrackerChoice {
  id: number;
  name: string;
  kind: TrackerKind;
  icon: TrackerIconSetting;
  scope: "project" | "instance";
}

export interface IssueTasks {
  links: TrackerLink[];
  integrations: TrackerChoice[];
}

export interface GroupingRule {
  id: number;
  project_id: number;
  position: number;
  matcher: string;
  template: string;
}

export interface CreateGroupingRuleInput {
  matcher: string;
  template: string;
}

export type UpdateGroupingRuleInput = CreateGroupingRuleInput;

export type GroupingRuleMoveDirection = "up" | "down";

// MergedIssue is the shape GET /api/v1/issues/{id} returns for a tombstoned
// (merged-away) issue instead of the normal IssueDetail body.
export interface MergedIssue {
  merged_into_id: number;
}

export type IssueDetailResult = IssueDetail | MergedIssue;

export function isMergedIssue(result: IssueDetailResult): result is MergedIssue {
  return "merged_into_id" in result;
}

export type FetchLike = (url: string, init?: RequestInit) => Promise<Response>;

export class ApiError extends Error {
  readonly status: number;
  /**
   * Seconds from the `Retry-After` header, when the server sent one. The login
   * limiter (`internal/auth/limiter.go`) sets it on 429 so the form can say how
   * long to wait instead of reporting a bare failure.
   */
  readonly retryAfterSeconds: number | null;
  /** The parsed JSON body, for endpoints whose refusal carries more than a message. */
  readonly body: unknown;

  constructor(status: number, message: string, retryAfterSeconds: number | null = null, body: unknown = null) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.retryAfterSeconds = retryAfterSeconds;
    this.body = body;
  }
}

export type UserRole = "owner" | "member";

export interface ProjectIssueCounts {
  project_slug: string;
  unresolved_14d: number;
  new_24h: number;
}

export interface AuthenticatedUser {
  id: number;
  name: string;
  email: string;
  role: UserRole;
}

// ManagedUser is the owner-only administrative view: every field the
// /users list and mutation endpoints expose.
export interface ManagedUser {
  id: number;
  email: string;
  name: string;
  role: UserRole;
  kind: "human" | "agent";
  deactivated_at: string | null;
  created_at: string;
}

export interface ListedUser extends ManagedUser {
  mfa_enabled: boolean;
}

export type LoginResult =
  | { readonly kind: "authenticated"; readonly user: AuthenticatedUser }
  | { readonly kind: "mfa_required" };

export interface MfaStatus {
  /** False for an account that signs in through SSO and has no password. */
  available: boolean;
  enabled: boolean;
  recovery_codes_remaining: number;
}

export interface MfaSetup {
  secret: string;
  otpauth_uri: string;
}

export interface AccountSession {
  id: number;
  user_agent: string;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  current: boolean;
}

/** The signed-in user's linked Telegram account and what it is sent personally. */
export interface TelegramLink {
  telegram_user_id: number;
  username: string;
  name: string;
  linked_at: string;
  notify_assigned: boolean;
  /** Slugs of the projects whose new issues and regressions come as a personal message. */
  projects: string[];
}

export interface TelegramStatus {
  /** Whether the server has an instance bot, which links accounts and sends personal messages. */
  available: boolean;
  bot_username: string | null;
  link: TelegramLink | null;
}

export interface TelegramLinkCode {
  code: string;
  /** Opens the instance bot with the code; null while its username is unknown. */
  deep_link: string | null;
  bot_username: string | null;
  expires_at: string;
}

export interface TelegramPreferences {
  notify_assigned: boolean;
  projects: string[];
}

export type AccessLevel = "read" | "read_write" | "admin";

// The server returns the raw token only once, in CreatedApiToken.
export interface SavedFilter {
  id: number;
  /** null for a filter of the every-project list. */
  project_slug: string | null;
  name: string;
  /** The issue list's URL query string. */
  query: string;
  /** Visible to everyone who can read the project. */
  shared: boolean;
  /** Written by the caller, who alone can delete it. */
  mine: boolean;
  author: { id: number; name: string };
  created_at: string;
}

export interface SavedFilterInput {
  name: string;
  query: string;
  shared: boolean;
}

export interface ApiToken {
  id: number;
  name: string;
  token_prefix: string;
  scope: AccessLevel;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
}

export interface CreatedApiToken {
  token: ApiToken;
  raw_token: string;
}

/** An autonomous AI agent: it reads issues over MCP and never signs in. */
export interface Agent {
  id: number;
  name: string;
  email: string;
  created_at: string;
  deactivated_at: string | null;
  projects: { id: number; slug: string; name: string }[];
  tokens: ApiToken[];
}

// AssignableUser mirrors the server's deliberately narrow
// /users/assignable shape. It must never gain `role` or `deactivated_at`:
// those are administrative facts a member must not learn about every user,
// and the server pins the exact key set with its own test.
export interface AssignableUser {
  id: number;
  name: string;
  email: string;
  kind: "human" | "agent";
}

export interface CreateUserInput {
  email: string;
  name: string;
  password: string;
  role: UserRole;
}

export interface UserChanges {
  name?: string;
  role?: UserRole;
  deactivated?: boolean;
}

export interface Credentials {
  email: string;
  password: string;
}

export interface SsoProviderEntry {
  slug: string;
  name: string;
}

// The unauthenticated shape GET /api/v1/auth/providers returns. There is no
// issuer or domain to show — just whether the deployment has SSO configured
// and each provider's slug and name, which is what the login page uses to
// render one button per provider. `provider` is the first provider's slug.
export interface AuthProviders {
  /** `required_for_members`: members cannot sign in with a password; owners still can. */
  sso: { enabled: boolean; provider?: string; providers?: SsoProviderEntry[]; required_for_members?: boolean };
  mcp_oauth?: { enabled: boolean };
}

export interface SsoClaimMapping {
  email: string;
  email_verified: string;
  name: string;
  domain: string;
  groups: string;
}

/** An identity provider as the owner sees it; the client secret is never returned. */
export interface SsoProvider {
  slug: string;
  name: string;
  issuer: string;
  client_id: string;
  client_secret_set: boolean;
  scopes: string[];
  use_userinfo: boolean;
  claims: SsoClaimMapping;
  allowed_domains: string[];
  allowed_groups: string[];
  link_by_email: boolean;
  source: "environment" | "api";
  created_at: string | null;
  updated_at: string | null;
}

export interface SsoProviderList {
  /** The redirect URI to register with every provider; empty when the server knows none. */
  callback_url: string;
  providers: SsoProvider[];
}

/** An empty client_secret on update keeps the stored one. */
export interface SsoProviderInput {
  slug: string;
  name: string;
  issuer: string;
  client_id: string;
  client_secret: string;
  scopes: string[];
  use_userinfo: boolean;
  claims: SsoClaimMapping;
  allowed_domains: string[];
  allowed_groups: string[];
  link_by_email: boolean;
}

// Standalone rather than a PolundraApi method: it is called before sign-in,
// with no session-aware fetch to route through, so it goes straight to the
// global fetch like the rest of this module's request() calls do.
export async function fetchAuthProviders(): Promise<AuthProviders> {
  return request<AuthProviders>(fetch, "/api/v1/auth/providers", { method: "GET" });
}

export type InviteStatus = "pending" | "accepted" | "revoked" | "expired";

export interface Invite {
  id: number;
  email: string;
  group_id: number | null;
  status: InviteStatus;
  created_at: string;
  expires_at: string;
  accepted_at: string | null;
  revoked_at: string | null;
}

export interface CreateInviteInput {
  email: string;
  group_id: number | null;
  expires_in_days: number;
}

/** `path` is `/invite/<token>`; the token is returned only once. */
export interface CreatedInvite {
  invite: Invite;
  path: string;
}

export interface Invitation {
  email: string;
  expires_at: string;
}

export interface AcceptInviteInput {
  token: string;
  name: string;
  password: string;
}

export async function lookupInvite(token: string): Promise<Invitation> {
  return request<Invitation>(fetch, invitePath, { method: "POST", json: { token } });
}

export async function acceptInvite(input: AcceptInviteInput): Promise<AuthenticatedUser> {
  const body = await request<{ user: AuthenticatedUser }>(fetch, `${invitePath}/accept`, { method: "POST", json: input });
  return body.user;
}

export async function startOAuthRequest(query: string): Promise<string> {
  const body = await request<{ rid: string }>(fetch, oauthRequestsPath, { method: "POST", json: { query } });
  return body.rid;
}

export interface OAuthConsent {
  client_name: string;
  client_host: string | null;
  verified: boolean;
  redirect_host: string;
  redirect_host_differs: boolean;
  loopback_redirect: boolean;
  requested_write: boolean;
}

export interface OAuthRequestState {
  consent?: OAuthConsent;
  refusal?: { message: string };
  redirect?: string;
}

export interface ConnectedApp {
  id: number;
  client_name: string;
  client_host: string | null;
  verified: boolean;
  scope: string;
  created_at: string;
  last_used_at: string | null;
}

// Group is the /api/v1/groups list shape: metadata plus counts. An empty
// group (member_count and project_count both 0) is a normal state, not an
// error — there is deliberately no grandfathering group.
export interface Group {
  id: number;
  name: string;
  member_count: number;
  project_count: number;
  created_at: string;
}

// GroupDetail is what GET /api/v1/groups/{id} adds to Group: the exact
// membership and project grants, by id.
export interface GroupDetail extends Group {
  user_ids: number[];
  project_ids: number[];
}

export interface CreateGroupInput {
  name: string;
}

export interface GroupChanges {
  name: string;
}

export interface PolundraApi {
  login(credentials: Credentials): Promise<LoginResult>;
  /** Second sign-in step: an authenticator code or a recovery code. */
  completeMfaLogin(code: string): Promise<AuthenticatedUser>;
  getMfaStatus(): Promise<MfaStatus>;
  beginMfaSetup(password: string): Promise<MfaSetup>;
  /** Resolves to the recovery codes, shown this once. */
  enableMfa(code: string): Promise<string[]>;
  regenerateRecoveryCodes(code: string): Promise<string[]>;
  disableMfa(password: string, code: string): Promise<void>;
  resetUserMfa(id: number): Promise<void>;
  logout(): Promise<void>;
  me(): Promise<AuthenticatedUser>;
  listProjects(): Promise<Project[]>;
  createProject(input: CreateProjectInput): Promise<Project>;
  updateProject(slug: string, input: UpdateProjectInput): Promise<Project>;
  updateSourceLinks(slug: string, setting: SourceLinkSetting): Promise<Project>;
  updateAllowedDomains(slug: string, domains: string[]): Promise<Project>;
  updateEventRateLimit(slug: string, perMinute: number | null): Promise<Project>;
  listKeys(slug: string): Promise<Key[]>;
  createKey(slug: string, input: CreateKeyInput): Promise<CreatedKey>;
  revokeKey(slug: string, keyId: number): Promise<void>;
  listArtifactTokens(slug: string): Promise<ArtifactToken[]>;
  createArtifactToken(slug: string, name: string): Promise<CreatedArtifactToken>;
  revokeArtifactToken(slug: string, tokenId: number): Promise<void>;
  listArtifacts(slug: string, options?: ListArtifactsOptions): Promise<ArtifactPage>;
  deleteArtifact(slug: string, type: ArtifactType, id: number): Promise<void>;
  /** A null slug lists every project the caller can read. */
  listIssues(slug: string | null, filters?: IssueFilters): Promise<IssuePage>;
  listTagKeys(slug: string): Promise<TagKeyFacet[]>;
  listTagValues(slug: string, key: string, query?: string, signal?: AbortSignal): Promise<TagValue[]>;
  getIssue(id: number): Promise<IssueDetailResult>;
  recordIssueView(id: number): Promise<void>;
  patchIssue(id: number, changes: IssueChanges): Promise<IssueDetail>;
  listIssueEvents(id: number, options?: ListIssueEventsOptions): Promise<{ events: EventSummary[]; next_cursor: string | null }>;
  getEvent(eventId: string): Promise<EventDetail>;
  getIssueStats(id: number, period: StatsPeriod): Promise<Bucket[]>;
  createDigestLink(id: number, ttl: DigestLinkTTL): Promise<DigestLink>;
  revokeDigestLinks(id: number): Promise<void>;
  listIssueUsers(id: number): Promise<IssueUsersFacet>;
  listIssueFeedback(id: number): Promise<UserFeedbackPage>;
  listIssueChanges(id: number, before?: number): Promise<IssueChangesPage>;
  getTimeline(eventId: string): Promise<Span[]>;
  getDataScrubbing(slug: string): Promise<DataScrubbingView>;
  updateDataScrubbing(slug: string, input: DataScrubbing): Promise<DataScrubbing>;
  previewDataScrubbing(slug: string, config: DataScrubbing, source: ScrubPreviewSource): Promise<ScrubPreview>;
  getGlobalScrubbing(): Promise<GlobalScrubbingView>;
  listSsoProviders(): Promise<SsoProviderList>;
  createSsoProvider(input: SsoProviderInput): Promise<SsoProvider>;
  updateSsoProvider(slug: string, input: SsoProviderInput): Promise<SsoProvider>;
  deleteSsoProvider(slug: string): Promise<void>;
  getInboundFilters(slug: string): Promise<InboundFilters>;
  getSpikeProtection(slug: string): Promise<SpikeProtection>;
  updateSpikeProtection(slug: string, input: SpikeProtectionInput): Promise<SpikeProtection>;
  updateInboundFilters(slug: string, input: InboundFiltersInput): Promise<InboundFilters>;
  updateGlobalScrubbing(input: GlobalScrubbing): Promise<GlobalScrubbing>;
  previewGlobalScrubbing(rules: ScrubRule[], sample: string): Promise<ScrubPreview>;
  /** A null slug addresses the instance-wide channels in this and the other channel calls. */
  listNotificationChannels(slug: NotificationScope): Promise<NotificationChannel[]>;
  createNotificationChannel(slug: NotificationScope, input: NotificationChannelInput): Promise<NotificationChannel>;
  updateNotificationChannel(slug: NotificationScope, channelId: number, input: NotificationChannelInput): Promise<NotificationChannel>;
  deleteNotificationChannel(slug: NotificationScope, channelId: number): Promise<void>;
  /** Sends a sample message now; rejects with the destination's own error when it refuses. */
  testNotificationChannel(slug: NotificationScope, channelId: number): Promise<void>;
  /** The channel's last 100 send attempts, newest first. */
  listNotificationAttempts(slug: NotificationScope, channelId: number): Promise<NotificationAttempt[]>;
  /** The rules that mute every channel of the project, instance-wide ones included. */
  getNotificationMuteRules(slug: string): Promise<NotificationMuteRule[]>;
  updateNotificationMuteRules(slug: string, rules: NotificationMuteRule[]): Promise<NotificationMuteRule[]>;
  /** A null slug addresses the instance-wide integrations in this and the other integration calls. */
  listTrackerIntegrations(slug: string | null): Promise<TrackerIntegration[]>;
  createTrackerIntegration(slug: string | null, input: TrackerIntegrationInput): Promise<TrackerIntegration>;
  updateTrackerIntegration(slug: string | null, integrationId: number, input: TrackerIntegrationInput): Promise<TrackerIntegration>;
  deleteTrackerIntegration(slug: string | null, integrationId: number): Promise<void>;
  /** The request a saved integration would send for a sample issue. Nothing is sent. */
  previewTrackerIntegration(slug: string | null, integrationId: number): Promise<TrackerPreview>;
  getIssueTasks(issueId: number): Promise<IssueTasks>;
  /** Waits for the tracker, which can take up to 30 seconds. */
  createIssueTask(issueId: number, integrationId: number): Promise<TrackerLink>;
  attachIssueTask(issueId: number, url: string, integrationId: number | null): Promise<TrackerLink>;
  unlinkIssueTask(issueId: number, linkId: number): Promise<void>;
  listGroupingRules(slug: string): Promise<GroupingRule[]>;
  createGroupingRule(slug: string, input: CreateGroupingRuleInput): Promise<GroupingRule>;
  updateGroupingRule(slug: string, ruleId: number, input: UpdateGroupingRuleInput): Promise<GroupingRule>;
  moveGroupingRule(slug: string, ruleId: number, direction: GroupingRuleMoveDirection): Promise<GroupingRule>;
  deleteGroupingRule(slug: string, ruleId: number): Promise<void>;
  mergeIssue(id: number, targetId: number): Promise<IssueDetail>;
  deleteIssue(id: number): Promise<void>;
  /** Resolves to how many of `ids` were deleted; at most 100 ids per call. */
  deleteIssues(ids: readonly number[]): Promise<number>;
  /** Deletes up to 1000 issues matching `filters` per call; `has_more` asks for another. */
  deleteMatchingIssues(slug: string, filters: IssueFilters): Promise<DeletedMatchingIssues>;
  listUsers(): Promise<ListedUser[]>;
  /**
   * `GET /api/v1/users/assignable?project=`, the list behind the issue's
   * assignee menu. `?project=` is required server-side, and assignability is
   * enforced there too, not just by what the menu offers.
   */
  listAssignableUsers(projectSlug: string): Promise<AssignableUser[]>;
  createUser(input: CreateUserInput): Promise<ManagedUser>;
  listInvites(): Promise<Invite[]>;
  createInvite(input: CreateInviteInput): Promise<CreatedInvite>;
  revokeInvite(id: number): Promise<Invite>;
  patchUser(id: number, changes: UserChanges): Promise<ManagedUser>;
  setUserPassword(id: number, password: string): Promise<void>;
  changeOwnPassword(currentPassword: string, newPassword: string): Promise<void>;
  renameSelf(name: string): Promise<AuthenticatedUser>;
  listOwnGroups(): Promise<string[]>;
  listIssueCounts(): Promise<ProjectIssueCounts[]>;
  listSessions(): Promise<AccountSession[]>;
  revokeSession(id: number): Promise<void>;
  revokeOtherSessions(): Promise<void>;
  getTelegramStatus(): Promise<TelegramStatus>;
  createTelegramLinkCode(): Promise<TelegramLinkCode>;
  unlinkTelegram(): Promise<void>;
  setTelegramPreferences(preferences: TelegramPreferences): Promise<TelegramStatus>;
  /** A null slug is the every-project list. */
  listSavedFilters(slug: string | null): Promise<SavedFilter[]>;
  createSavedFilter(slug: string | null, input: SavedFilterInput): Promise<SavedFilter>;
  deleteSavedFilter(id: number): Promise<void>;
  listApiTokens(): Promise<ApiToken[]>;
  createApiToken(name: string, expiresInDays: number | null, scope: AccessLevel): Promise<CreatedApiToken>;
  revokeApiToken(id: number): Promise<void>;
  listAgents(): Promise<Agent[]>;
  createAgent(name: string, projectIds: number[]): Promise<Agent>;
  createAgentToken(agentId: number, name: string, expiresInDays: number | null, scope: AccessLevel): Promise<CreatedApiToken>;
  revokeAgentToken(agentId: number, tokenId: number): Promise<void>;
  describeOAuthRequest(rid: string): Promise<OAuthRequestState>;
  decideOAuthRequest(rid: string, approve: boolean, access: AccessLevel): Promise<OAuthRequestState>;
  listConnectedApps(): Promise<ConnectedApp[]>;
  revokeConnectedApp(id: number): Promise<void>;
  listGroups(): Promise<Group[]>;
  getGroup(id: number): Promise<GroupDetail>;
  createGroup(input: CreateGroupInput): Promise<Group>;
  renameGroup(id: number, changes: GroupChanges): Promise<Group>;
  deleteGroup(id: number): Promise<void>;
  replaceGroupMembers(id: number, userIds: number[]): Promise<number[]>;
  replaceGroupProjects(id: number, projectIds: number[]): Promise<number[]>;
}

export type DigestLinkTTL = "1h" | "24h" | "7d";

export interface DigestLink {
  url: string;
  expires_at: string;
}

export function createApi(fetchImpl: FetchLike = fetch): PolundraApi {
  return {
    login: async (credentials) => {
      const body = await request<{ user?: AuthenticatedUser; mfa_required?: boolean }>(fetchImpl, "/api/v1/auth/login", {
        method: "POST",
        json: credentials
      });
      if (body.mfa_required === true) {
        return { kind: "mfa_required" };
      }
      if (body.user === undefined) {
        throw new ApiError(500, "sign-in response carried no user");
      }
      return { kind: "authenticated", user: body.user };
    },
    completeMfaLogin: async (code) => {
      const body = await request<{ user: AuthenticatedUser }>(fetchImpl, loginMfaPath, { method: "POST", json: { code } });
      return body.user;
    },
    getMfaStatus: async () => request<MfaStatus>(fetchImpl, mfaPath, { method: "GET" }),
    beginMfaSetup: async (password) => request<MfaSetup>(fetchImpl, `${mfaPath}/setup`, { method: "POST", json: { password } }),
    enableMfa: async (code) => {
      const body = await request<{ recovery_codes: string[] }>(fetchImpl, `${mfaPath}/enable`, { method: "POST", json: { code } });
      return body.recovery_codes;
    },
    regenerateRecoveryCodes: async (code) => {
      const body = await request<{ recovery_codes: string[] }>(fetchImpl, `${mfaPath}/recovery-codes`, {
        method: "POST",
        json: { code }
      });
      return body.recovery_codes;
    },
    disableMfa: async (password, code) => {
      await request<void>(fetchImpl, `${mfaPath}/disable`, { method: "POST", json: { password, code }, expectNoContent: true });
    },
    resetUserMfa: async (id) => {
      await request<void>(fetchImpl, `${usersPath}/${id}/mfa`, { method: "DELETE", expectNoContent: true });
    },
    logout: async () => {
      await request<void>(fetchImpl, "/api/v1/auth/logout", { method: "POST", expectNoContent: true });
    },
    me: async () => {
      const body = await request<{ user: AuthenticatedUser }>(fetchImpl, "/api/v1/auth/me", { method: "GET" });
      return body.user;
    },
    listProjects: async () => {
      const body = await request<{ projects: Project[] }>(fetchImpl, "/api/v1/projects", { method: "GET" });
      return body.projects;
    },
    createProject: async (input) => {
      const body = await request<{ project: Project }>(fetchImpl, "/api/v1/projects", { method: "POST", json: input });
      return body.project;
    },
    updateProject: async (slug, input) => {
      const body = await request<{ project: Project }>(fetchImpl, `/api/v1/projects/${encodeURIComponent(slug)}`, {
        method: "PATCH",
        json: input
      });
      return body.project;
    },
    updateSourceLinks: async (slug, setting) => {
      const body = await request<{ project: Project }>(
        fetchImpl,
        `/api/v1/projects/${encodeURIComponent(slug)}/source-links`,
        { method: "PUT", json: setting }
      );
      return body.project;
    },
    updateAllowedDomains: async (slug, domains) => {
      const body = await request<{ project: Project }>(
        fetchImpl,
        `/api/v1/projects/${encodeURIComponent(slug)}/allowed-domains`,
        { method: "PUT", json: { allowed_domains: domains } }
      );
      return body.project;
    },
    updateEventRateLimit: async (slug, perMinute) => {
      const body = await request<{ project: Project }>(
        fetchImpl,
        `/api/v1/projects/${encodeURIComponent(slug)}/rate-limit`,
        { method: "PUT", json: { event_rate_limit_per_minute: perMinute } }
      );
      return body.project;
    },
    listKeys: async (slug) => {
      const body = await request<{ keys: Key[] }>(fetchImpl, keysPath(slug), { method: "GET" });
      return body.keys;
    },
    createKey: async (slug, input) => {
      return request<CreatedKey>(fetchImpl, keysPath(slug), { method: "POST", json: input });
    },
    revokeKey: async (slug, keyId) => {
      await request<void>(fetchImpl, `${keysPath(slug)}/${keyId}/revoke`, { method: "POST", expectNoContent: true });
    },
    listArtifactTokens: async (slug) => {
      const body = await request<{ tokens: ArtifactToken[] }>(fetchImpl, artifactTokensPath(slug), { method: "GET" });
      return body.tokens;
    },
    createArtifactToken: async (slug, name) => {
      return request<CreatedArtifactToken>(fetchImpl, artifactTokensPath(slug), { method: "POST", json: { name } });
    },
    revokeArtifactToken: async (slug, tokenId) => {
      await request<void>(fetchImpl, `${artifactTokensPath(slug)}/${tokenId}/revoke`, {
        method: "POST",
        expectNoContent: true
      });
    },
    listArtifacts: async (slug, options = {}) => {
      const query = new URLSearchParams();
      if (options.type) query.set("type", options.type);
      if (options.limit) query.set("limit", String(options.limit));
      if (options.cursor) query.set("cursor", options.cursor);
      const suffix = query.size === 0 ? "" : `?${query.toString()}`;
      return request<ArtifactPage>(fetchImpl, `${artifactsPath(slug)}${suffix}`, { method: "GET" });
    },
    deleteArtifact: async (slug, type, id) => {
      await request<void>(fetchImpl, `${artifactsPath(slug)}/${type}/${id}`, { method: "DELETE", expectNoContent: true });
    },
    listIssues: async (slug, filters = {}) => {
      const query = issueFilterQuery(filters);
      if (filters.sort) query.set("sort", filters.sort);
      if (filters.limit) query.set("limit", String(filters.limit));
      if (filters.cursor) query.set("cursor", filters.cursor);
      const suffix = query.toString() ? `?${query.toString()}` : "";
      const path = slug === null ? "/api/v1/issues" : `/api/v1/projects/${encodeURIComponent(slug)}/issues`;
      return request<IssuePage>(fetchImpl, `${path}${suffix}`, { method: "GET" });
    },
    deleteIssue: async (id) => {
      await request<void>(fetchImpl, `/api/v1/issues/${id}`, { method: "DELETE", expectNoContent: true });
    },
    deleteIssues: async (ids) => {
      const query = new URLSearchParams();
      for (const id of ids) query.append("id", String(id));
      const body = await request<{ deleted: number }>(fetchImpl, `/api/v1/issues?${query.toString()}`, { method: "DELETE" });
      return body.deleted;
    },
    deleteMatchingIssues: async (slug, filters) => {
      const query = issueFilterQuery(filters);
      const suffix = query.toString() ? `?${query.toString()}` : "";
      return request<DeletedMatchingIssues>(fetchImpl, `/api/v1/projects/${encodeURIComponent(slug)}/issues${suffix}`, {
        method: "DELETE"
      });
    },
    listTagKeys: async (slug) => {
      const body = await request<{ tags: TagKeyFacet[] }>(fetchImpl, tagsPath(slug), { method: "GET" });
      return body.tags;
    },
    listTagValues: async (slug, key, query, signal) => {
      const suffix = query ? `?query=${encodeURIComponent(query)}` : "";
      const body = await request<{ values: TagValue[] }>(
        fetchImpl,
        `${tagsPath(slug)}/${encodeURIComponent(key)}/values${suffix}`,
        { method: "GET", signal }
      );
      return body.values;
    },
    getIssue: async (id) => request<IssueDetailResult>(fetchImpl, `/api/v1/issues/${id}`, { method: "GET" }),
    recordIssueView: async (id) => {
      await request<void>(fetchImpl, `/api/v1/issues/${id}/view`, { method: "POST", expectNoContent: true });
    },
    patchIssue: async (id, changes) => request<IssueDetail>(fetchImpl, `/api/v1/issues/${id}`, { method: "PATCH", json: changes }),
    listIssueEvents: async (id, options) => {
      const query = new URLSearchParams();
      if (options?.cursor) {
        query.set("cursor", options.cursor);
      }
      // Omitted rather than sent as "newest": the server defaults to it, and a
      // cursor only means anything under the order that produced it.
      if (options?.order === "oldest") {
        query.set("order", "oldest");
      }
      if (options?.environment) {
        query.set("environment", options.environment);
      }
      if (options?.start) {
        query.set("start", options.start);
      }
      if (options?.end) {
        query.set("end", options.end);
      }
      const search = query.toString();
      const suffix = search === "" ? "" : `?${search}`;
      return request<{ events: EventSummary[]; next_cursor: string | null }>(fetchImpl, `/api/v1/issues/${id}/events${suffix}`, { method: "GET" });
    },
    getEvent: async (eventId) => {
      const body = await request<{ event: EventDetail }>(
        fetchImpl,
        `/api/v1/events/${encodeURIComponent(eventId)}`,
        { method: "GET" }
      );
      return body.event;
    },
    getIssueStats: async (id, period) => {
      const body = await request<{ period: string; buckets: Bucket[] }>(fetchImpl, `/api/v1/issues/${id}/stats?period=${period}`, { method: "GET" });
      return body.buckets;
    },
    createDigestLink: async (id, ttl) => {
      return request<DigestLink>(fetchImpl, `/api/v1/issues/${id}/digest-links`, { method: "POST", json: { ttl } });
    },
    revokeDigestLinks: async (id) => {
      await request<void>(fetchImpl, `/api/v1/issues/${id}/digest-links`, { method: "DELETE", expectNoContent: true });
    },
    // No `limit` param: mirrors listIssueEvents above — the server defaults
    // it (parseFacetLimit in internal/api/users_facet.go), and this facet
    // has no UI control that would need to change it.
    listIssueUsers: async (id) => {
      return request<IssueUsersFacet>(fetchImpl, `/api/v1/issues/${id}/users`, { method: "GET" });
    },
    listIssueFeedback: async (id) => {
      return request<UserFeedbackPage>(fetchImpl, `/api/v1/issues/${id}/feedback`, { method: "GET" });
    },
    listIssueChanges: async (id, before) => {
      const query = before === undefined ? "" : `?before=${before}`;
      return request<IssueChangesPage>(fetchImpl, `/api/v1/issues/${id}/changes${query}`, { method: "GET" });
    },
    getTimeline: async (eventId) => {
      const body = await request<{ spans: Span[] }>(
        fetchImpl,
        `/api/v1/events/${encodeURIComponent(eventId)}/timeline`,
        { method: "GET" },
      );
      return body.spans;
    },
    getDataScrubbing: async (slug) => {
      return request<DataScrubbingView>(fetchImpl, dataScrubbingPath(slug), { method: "GET" });
    },
    updateDataScrubbing: async (slug, input) => {
      return request<DataScrubbing>(fetchImpl, dataScrubbingPath(slug), { method: "PUT", json: input });
    },
    getInboundFilters: async (slug) => {
      return request<InboundFilters>(fetchImpl, inboundFiltersPath(slug), { method: "GET" });
    },
    getSpikeProtection: async (slug) => {
      return request<SpikeProtection>(fetchImpl, spikeProtectionPath(slug), { method: "GET" });
    },
    updateSpikeProtection: async (slug, input) => {
      return request<SpikeProtection>(fetchImpl, spikeProtectionPath(slug), { method: "PUT", json: input });
    },
    updateInboundFilters: async (slug, input) => {
      return request<InboundFilters>(fetchImpl, inboundFiltersPath(slug), { method: "PUT", json: input });
    },
    previewDataScrubbing: async (slug, config, source) => {
      return request<ScrubPreview>(fetchImpl, `${dataScrubbingPath(slug)}/preview`, {
        method: "POST",
        json: { config, ...source }
      });
    },
    getGlobalScrubbing: async () => {
      return request<GlobalScrubbingView>(fetchImpl, globalScrubbingPath, { method: "GET" });
    },
    listSsoProviders: async () => {
      return request<SsoProviderList>(fetchImpl, ssoProvidersPath, { method: "GET" });
    },
    createSsoProvider: async (input) => {
      return request<SsoProvider>(fetchImpl, ssoProvidersPath, { method: "POST", json: input });
    },
    updateSsoProvider: async (slug, input) => {
      return request<SsoProvider>(fetchImpl, `${ssoProvidersPath}/${encodeURIComponent(slug)}`, { method: "PUT", json: input });
    },
    deleteSsoProvider: async (slug) => {
      await request<void>(fetchImpl, `${ssoProvidersPath}/${encodeURIComponent(slug)}`, { method: "DELETE", expectNoContent: true });
    },
    updateGlobalScrubbing: async (input) => {
      return request<GlobalScrubbing>(fetchImpl, globalScrubbingPath, { method: "PUT", json: input });
    },
    previewGlobalScrubbing: async (rules, sample) => {
      return request<ScrubPreview>(fetchImpl, `${globalScrubbingPath}/preview`, { method: "POST", json: { rules, sample } });
    },
    listGroupingRules: async (slug) => {
      const body = await request<{ rules: GroupingRule[] }>(fetchImpl, groupingRulesPath(slug), { method: "GET" });
      return body.rules;
    },
    createGroupingRule: async (slug, input) => {
      return request<GroupingRule>(fetchImpl, groupingRulesPath(slug), { method: "POST", json: input });
    },
    updateGroupingRule: async (slug, ruleId, input) => {
      return request<GroupingRule>(fetchImpl, `${groupingRulesPath(slug)}/${ruleId}`, { method: "PATCH", json: input });
    },
    moveGroupingRule: async (slug, ruleId, direction) => {
      return request<GroupingRule>(fetchImpl, `${groupingRulesPath(slug)}/${ruleId}/move`, { method: "POST", json: { direction } });
    },
    deleteGroupingRule: async (slug, ruleId) => {
      await request<void>(fetchImpl, `${groupingRulesPath(slug)}/${ruleId}`, { method: "DELETE", expectNoContent: true });
    },
    listNotificationChannels: async (slug) => {
      const body = await request<{ channels: NotificationChannel[] }>(fetchImpl, notificationChannelsPath(slug), { method: "GET" });
      return body.channels;
    },
    createNotificationChannel: async (slug, input) => {
      return request<NotificationChannel>(fetchImpl, notificationChannelsPath(slug), { method: "POST", json: input });
    },
    updateNotificationChannel: async (slug, channelId, input) => {
      return request<NotificationChannel>(fetchImpl, `${notificationChannelsPath(slug)}/${channelId}`, { method: "PUT", json: input });
    },
    deleteNotificationChannel: async (slug, channelId) => {
      await request<void>(fetchImpl, `${notificationChannelsPath(slug)}/${channelId}`, { method: "DELETE", expectNoContent: true });
    },
    testNotificationChannel: async (slug, channelId) => {
      await request<void>(fetchImpl, `${notificationChannelsPath(slug)}/${channelId}/test`, { method: "POST", expectNoContent: true });
    },
    listNotificationAttempts: async (slug, channelId) => {
      const body = await request<{ attempts: NotificationAttempt[] }>(fetchImpl, `${notificationChannelsPath(slug)}/${channelId}/deliveries`, {
        method: "GET"
      });
      return body.attempts;
    },
    getNotificationMuteRules: async (slug) => {
      const body = await request<{ rules: NotificationMuteRule[] }>(fetchImpl, notificationMuteRulesPath(slug), { method: "GET" });
      return body.rules;
    },
    updateNotificationMuteRules: async (slug, rules) => {
      const body = await request<{ rules: NotificationMuteRule[] }>(fetchImpl, notificationMuteRulesPath(slug), { method: "PUT", json: { rules } });
      return body.rules;
    },
    listTrackerIntegrations: async (slug) => {
      const body = await request<{ integrations: TrackerIntegration[] }>(fetchImpl, trackerIntegrationsPath(slug), { method: "GET" });
      return body.integrations;
    },
    createTrackerIntegration: async (slug, input) => {
      return request<TrackerIntegration>(fetchImpl, trackerIntegrationsPath(slug), { method: "POST", json: input });
    },
    updateTrackerIntegration: async (slug, integrationId, input) => {
      return request<TrackerIntegration>(fetchImpl, `${trackerIntegrationsPath(slug)}/${integrationId}`, { method: "PUT", json: input });
    },
    deleteTrackerIntegration: async (slug, integrationId) => {
      await request<void>(fetchImpl, `${trackerIntegrationsPath(slug)}/${integrationId}`, { method: "DELETE", expectNoContent: true });
    },
    previewTrackerIntegration: async (slug, integrationId) => {
      return request<TrackerPreview>(fetchImpl, `${trackerIntegrationsPath(slug)}/${integrationId}/preview`, { method: "POST" });
    },
    getIssueTasks: async (issueId) => request<IssueTasks>(fetchImpl, issueTasksPath(issueId), { method: "GET" }),
    createIssueTask: async (issueId, integrationId) => {
      return request<TrackerLink>(fetchImpl, issueTasksPath(issueId), { method: "POST", json: { integration_id: integrationId } });
    },
    attachIssueTask: async (issueId, url, integrationId) => {
      const json = integrationId === null ? { url } : { url, integration_id: integrationId };
      return request<TrackerLink>(fetchImpl, `${issueTasksPath(issueId)}/attach`, { method: "POST", json });
    },
    unlinkIssueTask: async (issueId, linkId) => {
      await request<void>(fetchImpl, `${issueTasksPath(issueId)}/${linkId}`, { method: "DELETE", expectNoContent: true });
    },
    mergeIssue: async (id, targetId) => {
      return request<IssueDetail>(fetchImpl, `/api/v1/issues/${id}/merge`, { method: "POST", json: { target_id: targetId } });
    },
    listUsers: async () => {
      const body = await request<{ users: ListedUser[] }>(fetchImpl, usersPath, { method: "GET" });
      return body.users;
    },
    listAssignableUsers: async (projectSlug) => {
      const body = await request<{ users: AssignableUser[] }>(
        fetchImpl,
        `${usersPath}/assignable?project=${encodeURIComponent(projectSlug)}`,
        { method: "GET" },
      );
      return body.users;
    },
    createUser: async (input) => {
      const body = await request<{ user: ManagedUser }>(fetchImpl, usersPath, { method: "POST", json: input });
      return body.user;
    },
    listInvites: async () => {
      const body = await request<{ invites: Invite[] }>(fetchImpl, invitesPath, { method: "GET" });
      return body.invites;
    },
    createInvite: async (input) => request<CreatedInvite>(fetchImpl, invitesPath, { method: "POST", json: input }),
    revokeInvite: async (id) => {
      const body = await request<{ invite: Invite }>(fetchImpl, `${invitesPath}/${id}/revoke`, { method: "POST" });
      return body.invite;
    },
    patchUser: async (id, changes) => {
      const body = await request<{ user: ManagedUser }>(fetchImpl, `${usersPath}/${id}`, { method: "PATCH", json: changes });
      return body.user;
    },
    setUserPassword: async (id, password) => {
      await request<void>(fetchImpl, `${usersPath}/${id}/password`, { method: "POST", json: { password }, expectNoContent: true });
    },
    changeOwnPassword: async (currentPassword, newPassword) => {
      await request<void>(fetchImpl, "/api/v1/auth/password", {
        method: "POST",
        json: { current_password: currentPassword, new_password: newPassword },
        expectNoContent: true
      });
    },
    renameSelf: async (name) => {
      const body = await request<{ user: AuthenticatedUser }>(fetchImpl, "/api/v1/auth/me", { method: "PATCH", json: { name } });
      return body.user;
    },
    listIssueCounts: async () => {
      const body = await request<{ projects: ProjectIssueCounts[] }>(fetchImpl, "/api/v1/issues/counts", { method: "GET" });
      return body.projects;
    },
    listOwnGroups: async () => {
      const body = await request<{ groups: string[] }>(fetchImpl, "/api/v1/auth/groups", { method: "GET" });
      return body.groups;
    },
    listSessions: async () => {
      const body = await request<{ sessions: AccountSession[] }>(fetchImpl, sessionsPath, { method: "GET" });
      return body.sessions;
    },
    revokeSession: async (id) => {
      await request<void>(fetchImpl, `${sessionsPath}/${id}`, { method: "DELETE", expectNoContent: true });
    },
    revokeOtherSessions: async () => {
      await request<void>(fetchImpl, `${sessionsPath}/revoke-others`, { method: "POST", expectNoContent: true });
    },
    getTelegramStatus: async () => request<TelegramStatus>(fetchImpl, telegramPath, { method: "GET" }),
    createTelegramLinkCode: async () => request<TelegramLinkCode>(fetchImpl, `${telegramPath}/code`, { method: "POST" }),
    unlinkTelegram: async () => {
      await request<void>(fetchImpl, telegramPath, { method: "DELETE", expectNoContent: true });
    },
    setTelegramPreferences: async (preferences) =>
      request<TelegramStatus>(fetchImpl, `${telegramPath}/preferences`, { method: "PUT", json: preferences }),
    listSavedFilters: async (slug) => {
      const body = await request<{ filters: SavedFilter[] }>(fetchImpl, savedFiltersPath(slug), { method: "GET" });
      return body.filters;
    },
    createSavedFilter: async (slug, input) =>
      request<SavedFilter>(fetchImpl, savedFiltersPath(slug), { method: "POST", json: input }),
    deleteSavedFilter: async (id) => {
      await request<void>(fetchImpl, `/api/v1/saved-filters/${id}`, { method: "DELETE", expectNoContent: true });
    },
    listApiTokens: async () => {
      const body = await request<{ tokens: ApiToken[] }>(fetchImpl, apiTokensPath, { method: "GET" });
      return body.tokens;
    },
    createApiToken: async (name, expiresInDays, scope) => {
      return request<CreatedApiToken>(fetchImpl, apiTokensPath, {
        method: "POST",
        json: { name, expires_in_days: expiresInDays, scope }
      });
    },
    revokeApiToken: async (id) => {
      await request<void>(fetchImpl, `${apiTokensPath}/${id}/revoke`, { method: "POST", expectNoContent: true });
    },
    listAgents: async () => {
      const body = await request<{ agents: Agent[] }>(fetchImpl, agentsPath, { method: "GET" });
      return body.agents;
    },
    createAgent: async (name, projectIds) => {
      const body = await request<{ agent: Agent }>(fetchImpl, agentsPath, { method: "POST", json: { name, project_ids: projectIds } });
      return body.agent;
    },
    createAgentToken: async (agentId, name, expiresInDays, scope) =>
      request<CreatedApiToken>(fetchImpl, `${agentsPath}/${agentId}/tokens`, {
        method: "POST",
        json: { name, expires_in_days: expiresInDays, scope }
      }),
    revokeAgentToken: async (agentId, tokenId) => {
      await request<void>(fetchImpl, `${agentsPath}/${agentId}/tokens/${tokenId}/revoke`, { method: "POST", expectNoContent: true });
    },
    describeOAuthRequest: async (rid) =>
      request<OAuthRequestState>(fetchImpl, `${oauthRequestsPath}/${encodeURIComponent(rid)}`, { method: "GET" }),
    decideOAuthRequest: async (rid, approve, access) =>
      request<OAuthRequestState>(fetchImpl, `${oauthRequestsPath}/${encodeURIComponent(rid)}/decision`, {
        method: "POST",
        json: { approve, access }
      }),
    listConnectedApps: async () => {
      const body = await request<{ grants: ConnectedApp[] }>(fetchImpl, connectedAppsPath, { method: "GET" });
      return body.grants;
    },
    revokeConnectedApp: async (id) => {
      await request<void>(fetchImpl, `${connectedAppsPath}/${id}/revoke`, { method: "POST", expectNoContent: true });
    },
    listGroups: async () => {
      const body = await request<{ groups: Group[] }>(fetchImpl, groupsPath, { method: "GET" });
      return body.groups;
    },
    getGroup: async (id) => request<GroupDetail>(fetchImpl, `${groupsPath}/${id}`, { method: "GET" }),
    createGroup: async (input) => {
      return request<Group>(fetchImpl, groupsPath, { method: "POST", json: input });
    },
    renameGroup: async (id, changes) => {
      return request<Group>(fetchImpl, `${groupsPath}/${id}`, { method: "PATCH", json: changes });
    },
    deleteGroup: async (id) => {
      await request<void>(fetchImpl, `${groupsPath}/${id}`, { method: "DELETE", expectNoContent: true });
    },
    // The response is the applied set, not the request body: the server
    // deduplicates and normalizes nil to [], so the caller must render what
    // comes back rather than assume the request body was stored verbatim.
    replaceGroupMembers: async (id, userIds) => {
      const body = await request<{ user_ids: number[] }>(fetchImpl, `${groupsPath}/${id}/members`, {
        method: "PUT",
        json: { user_ids: userIds }
      });
      return body.user_ids;
    },
    replaceGroupProjects: async (id, projectIds) => {
      const body = await request<{ project_ids: number[] }>(fetchImpl, `${groupsPath}/${id}/projects`, {
        method: "PUT",
        json: { project_ids: projectIds }
      });
      return body.project_ids;
    },
  };
}

interface RequestOptions {
  method: "GET" | "POST" | "PATCH" | "PUT" | "DELETE";
  json?: unknown;
  expectNoContent?: boolean;
  // Lets a caller cancel an in-flight GET — autocomplete uses it so a stale
  // suggestion request can't resolve after a newer keystroke superseded it.
  signal?: AbortSignal;
}

async function request<T>(fetchImpl: FetchLike, url: string, options: RequestOptions): Promise<T> {
  const init: RequestInit = { method: options.method, credentials: "same-origin", signal: options.signal };
  if (options.json !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(options.json);
  }

  const response = await fetchImpl(url, init);
  if (!response.ok) {
    const body = await errorBody(response);
    throw new ApiError(response.status, errorMessage(response.status, body), retryAfterSeconds(response), body);
  }
  if (options.expectNoContent) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

function retryAfterSeconds(response: Response): number | null {
  const header = response.headers.get("Retry-After");
  if (header === null) {
    return null;
  }
  const seconds = Number.parseInt(header, 10);
  return Number.isFinite(seconds) && seconds >= 0 ? seconds : null;
}

async function errorBody(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch {
    return null;
  }
}

function errorMessage(status: number, body: unknown): string {
  const error = (body as { error?: unknown } | null)?.error;
  return typeof error === "string" && error !== "" ? error : `request failed with status ${status}`;
}

const usersPath = "/api/v1/users";
const invitesPath = `${usersPath}/invites`;
const invitePath = "/api/v1/auth/invite";
const sessionsPath = "/api/v1/auth/sessions";
const telegramPath = "/api/v1/auth/telegram";
export const loginMfaPath = "/api/v1/auth/login/mfa";
const mfaPath = "/api/v1/auth/mfa";
const apiTokensPath = "/api/v1/auth/tokens";
const agentsPath = "/api/v1/agents";
const oauthRequestsPath = "/api/v1/oauth/requests";
const connectedAppsPath = "/api/v1/oauth/grants";
const globalScrubbingPath = "/api/v1/settings/data-scrubbing";
const ssoProvidersPath = "/api/v1/settings/sso-providers";
const groupsPath = "/api/v1/groups";

function artifactsPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/artifacts`;
}

function artifactTokensPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/artifact-tokens`;
}

function keysPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/keys`;
}

function dataScrubbingPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/data-scrubbing`;
}

function spikeProtectionPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/spike-protection`;
}

function inboundFiltersPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/inbound-filters`;
}

function notificationMuteRulesPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/notification-mute-rules`;
}

function notificationChannelsPath(slug: NotificationScope): string {
  if (slug === null) {
    return "/api/v1/notification-channels";
  }
  return `/api/v1/projects/${encodeURIComponent(slug)}/notification-channels`;
}

function trackerIntegrationsPath(slug: string | null): string {
  return slug === null ? "/api/v1/tracker-integrations" : `/api/v1/projects/${encodeURIComponent(slug)}/tracker-integrations`;
}

function issueTasksPath(issueId: number): string {
  return `/api/v1/issues/${issueId}/tracker-links`;
}

function groupingRulesPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/grouping-rules`;
}

function savedFiltersPath(slug: string | null): string {
  return slug === null ? "/api/v1/saved-filters" : `/api/v1/projects/${encodeURIComponent(slug)}/saved-filters`;
}

function tagsPath(slug: string): string {
  return `/api/v1/projects/${encodeURIComponent(slug)}/tags`;
}
