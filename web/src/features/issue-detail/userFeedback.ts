import type { UserFeedback } from "@/api";

/** Who left the feedback, as precisely as they said. */
export function feedbackAuthor(item: Pick<UserFeedback, "name" | "contact_email">): string {
  if (item.name !== null && item.contact_email !== null) {
    return `${item.name} <${item.contact_email}>`;
  }
  return item.name ?? item.contact_email ?? "Anonymous";
}

/** The count above the list; says when only the newest are shown. */
export function feedbackCountLabel(total: number, shown: number): string {
  const noun = total === 1 ? "submission" : "submissions";
  if (shown < total) {
    return `${total} ${noun}, newest ${shown} shown`;
  }
  return `${total} ${noun}`;
}
