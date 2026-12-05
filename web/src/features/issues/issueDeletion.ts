import type { FaultlineApi, IssueFilters } from "../../api.ts";

export const MAX_IDS_PER_DELETE = 100;

export type IssueDeletion =
  | { kind: "selected"; ids: readonly number[] }
  | { kind: "matching"; slug: string; filters: IssueFilters };

type DeletingApi = Pick<FaultlineApi, "deleteIssues" | "deleteMatchingIssues">;

/** Deletes the whole selection, however many requests the server's per-call caps take, and resolves to the count deleted. */
export async function deleteIssueSelection(client: DeletingApi, deletion: IssueDeletion): Promise<number> {
  let deleted = 0;
  if (deletion.kind === "selected") {
    for (let start = 0; start < deletion.ids.length; start += MAX_IDS_PER_DELETE) {
      deleted += await client.deleteIssues(deletion.ids.slice(start, start + MAX_IDS_PER_DELETE));
    }
    return deleted;
  }
  for (;;) {
    const batch = await client.deleteMatchingIssues(deletion.slug, deletion.filters);
    deleted += batch.deleted;
    if (!batch.has_more || batch.deleted === 0) {
      return deleted;
    }
  }
}

export function deletionConfirmation(deletion: IssueDeletion): string {
  if (deletion.kind === "selected" && deletion.ids.length === 1) {
    return "This permanently deletes the issue and all of its events. A new event with the same fingerprint opens a new issue.";
  }
  const subject =
    deletion.kind === "selected"
      ? `the ${deletion.ids.length} selected issues`
      : "every issue in this project that matches the current filters";
  return `This permanently deletes ${subject} and all of their events. New events with the same fingerprints open new issues.`;
}
