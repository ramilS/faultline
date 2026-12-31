import type { ChangedStatus, ChangePerson, IssueChange } from "@/api";

import { absoluteTime } from "../../lib/time.ts";

const VIA: Record<IssueChange["source"], string | null> = { dashboard: null, mcp: "via MCP", telegram: "via Telegram" };

export function changeSummary(change: IssueChange, formatDate: (iso: string) => string = absoluteTime): string {
  switch (change.kind) {
    case "status":
      return `${statusText(change.before, formatDate)} → ${statusText(change.after, formatDate)}`;
    case "title":
      return `Title: ${titleText(change.before.title)} → ${titleText(change.after.title)}`;
    case "assignee":
      return `Assignee: ${assigneeText(change.before.assignee)} → ${assigneeText(change.after.assignee)}`;
    case "merge":
      return `Merged issue #${change.after.merged_issue_id} into this one`;
  }
}

export function changeVia(change: IssueChange): string | null {
  return VIA[change.source];
}

function statusText({ status, resolved_in_release, ignore_until }: ChangedStatus, formatDate: (iso: string) => string): string {
  switch (status) {
    case "unresolved":
      return "Unresolved";
    case "resolved":
      return resolved_in_release === null ? "Resolved" : `Resolved in ${resolved_in_release}`;
    case "ignored":
      if (ignore_until === null) {
        return "Ignored";
      }
      return ignore_until.kind === "duration"
        ? `Ignored until ${formatDate(ignore_until.until)}`
        : `Ignored until ${ignore_until.count.toLocaleString()} more ${ignore_until.kind}`;
  }
}

function titleText(title: string): string {
  return title === "" ? "computed title" : `“${title}”`;
}

function assigneeText(assignee: ChangePerson | null): string {
  if (assignee === null) {
    return "nobody";
  }
  return assignee.kind === "agent" ? `${assignee.name} (agent)` : assignee.name;
}
