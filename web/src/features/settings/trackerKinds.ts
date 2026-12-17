import type { TrackerKind, TrackerSettings } from "../../api.ts";

export type TrackerTextField = "team" | "repository" | "project" | "email" | "issueType";

interface TrackerFieldSpec {
  key: TrackerTextField;
  setting: keyof TrackerSettings;
  label: string;
  placeholder: string;
  hint?: string;
  accepts: RegExp;
  error: string;
}

interface TrackerKindSpec {
  label: string;
  /** null when the tracker has one address. `fallback` is what the server uses for a blank URL. */
  target: { label: string; placeholder: string; hint?: string; fallback?: string } | null;
  secret: { label: string; hint: string; missing: string | null };
  fields: readonly TrackerFieldSpec[];
  labels: { hint: string; placeholder: string; rule?: { accepts: RegExp; error: string } } | null;
}

const PROJECT_KEY: TrackerFieldSpec = {
  key: "project",
  setting: "project",
  label: "Project key",
  placeholder: "SHOP",
  hint: "The prefix of the project's task ids, such as SHOP in SHOP-42.",
  accepts: /^[a-z][a-z0-9_]{0,99}$/i,
  error: "Enter the project's key, such as SHOP."
};

const LABELS_HINT = "Comma-separated. Set on every task.";

export const TRACKER_KINDS: Record<TrackerKind, TrackerKindSpec> = {
  linear: {
    label: "Linear",
    target: null,
    secret: {
      label: "API key",
      hint: "A personal API key from Linear's Settings → Security & access. Tasks are created in the name of its owner.",
      missing: "Enter the API key."
    },
    fields: [
      {
        key: "team",
        setting: "team",
        label: "Team key",
        placeholder: "ENG",
        hint: "The prefix of the team's task ids, such as ENG in ENG-42.",
        accepts: /^([a-z0-9]{1,10}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$/i,
        error: "Enter the team's key, such as ENG."
      }
    ],
    labels: {
      hint: "Label ids (UUIDs), not names, separated by commas.",
      placeholder: "a1b2c3d4-0000-4000-8000-000000000000",
      rule: { accepts: /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i, error: "Linear takes label ids, which are UUIDs, not label names." }
    }
  },
  github: {
    label: "GitHub",
    target: {
      label: "API URL (optional)",
      placeholder: "https://api.github.com",
      hint: "Only for GitHub Enterprise Server, such as https://github.example.com/api/v3.",
      fallback: "https://api.github.com"
    },
    secret: {
      label: "Access token",
      hint: "A fine-grained personal access token with read and write access to the repository's issues.",
      missing: "Enter the access token."
    },
    fields: [
      {
        key: "repository",
        setting: "repository",
        label: "Repository",
        placeholder: "acme/shop",
        accepts: /^[\w.-]{1,100}\/[\w.-]{1,100}$/,
        error: "Enter the repository as owner/name, such as acme/shop."
      }
    ],
    labels: { hint: LABELS_HINT, placeholder: "bug, faultline" }
  },
  gitlab: {
    label: "GitLab",
    target: {
      label: "URL (optional)",
      placeholder: "https://gitlab.com",
      hint: "Only for a self-managed GitLab.",
      fallback: "https://gitlab.com"
    },
    secret: {
      label: "Access token",
      hint: "A personal, group or project access token with the api scope.",
      missing: "Enter the access token."
    },
    fields: [
      {
        key: "project",
        setting: "project",
        label: "Project",
        placeholder: "acme/shop",
        hint: "Its path or its numeric id.",
        accepts: /[^./]/,
        error: "Enter the project's path, such as acme/shop, or its numeric id."
      }
    ],
    labels: { hint: LABELS_HINT, placeholder: "bug, faultline" }
  },
  jira: {
    label: "Jira Cloud",
    target: {
      label: "Site URL",
      placeholder: "https://example.atlassian.net",
      hint: "Jira Cloud only: Jira Data Center and Server are not supported."
    },
    secret: {
      label: "API token",
      hint: "From the Atlassian account's Security → API tokens, created without scopes: a token with scopes does not work on the site URL.",
      missing: "Enter the API token."
    },
    fields: [
      {
        key: "email",
        setting: "email",
        label: "Account email",
        placeholder: "faultline@example.com",
        hint: "The Atlassian account the API token belongs to.",
        accepts: /^[^\s:@]+@[^\s:]+$/,
        error: "Enter the email of the account the API token belongs to."
      },
      PROJECT_KEY,
      {
        key: "issueType",
        setting: "issue_type",
        label: "Issue type",
        placeholder: "Task",
        hint: "As the Jira project names it. Blank means Task.",
        accepts: /^.{0,200}$/,
        error: "Enter at most 200 characters."
      }
    ],
    labels: {
      hint: `${LABELS_HINT} No spaces inside a label.`,
      placeholder: "bug, faultline",
      rule: { accepts: /^\S+$/, error: "A Jira label cannot contain spaces." }
    }
  },
  youtrack: {
    label: "YouTrack",
    target: { label: "URL", placeholder: "https://example.youtrack.cloud" },
    secret: {
      label: "Permanent token",
      hint: "From your YouTrack profile → Account Security, with the YouTrack scope.",
      missing: "Enter the permanent token."
    },
    fields: [{ ...PROJECT_KEY, accepts: /^([a-z][a-z0-9_]{0,99}|\d+-\d+)$/i }],
    labels: null
  },
  http: {
    label: "Custom HTTP",
    target: { label: "URL", placeholder: "https://tracker.example.com/api/issues", hint: "Receives one request per task." },
    secret: { label: "Token (optional)", hint: "Sent as Authorization: Bearer. For another scheme, use a header.", missing: null },
    fields: [],
    labels: null
  }
};

export const TRACKER_KIND_ORDER = Object.keys(TRACKER_KINDS) as TrackerKind[];

export const TASK_TEMPLATE_VARIABLES =
  ".Title .Body .IssueID .IssueTitle .IssueURL .ProjectName .ProjectSlug .Level .Culprit .Environment .Release .TimesSeen .UsersSeen .FirstSeen .LastSeen .StackTrace";
