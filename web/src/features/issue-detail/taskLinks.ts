import { ApiError, type IssueTasks, type TrackerChoice, type TrackerLink } from "../../api.ts";
import { webUrl } from "../../lib/linkify.ts";

export interface TaskFailure {
  message: string;
  reply: string;
  mayExist: boolean;
}

export function taskHref(link: TrackerLink): string | null {
  return webUrl(link.external_url);
}

export function taskLabel(link: TrackerLink): string {
  if (link.external_id !== "") {
    return link.external_id;
  }
  const href = taskHref(link);
  if (href === null) {
    return "Task";
  }
  const { host, pathname } = new URL(href);
  return `${host}${pathname.replace(/\/$/, "")}`;
}

export function taskPlace(link: TrackerLink): string {
  return link.integration_name === "" ? "its tracker" : link.integration_name;
}

export function trackersWithoutTask(tasks: IssueTasks): TrackerChoice[] {
  return tasks.integrations.filter((tracker) => !tasks.links.some((link) => link.integration_id === tracker.id && !link.merged));
}

export function hasRunningCreation(tasks: IssueTasks): boolean {
  return tasks.links.some((link) => link.state === "pending" && !link.stale);
}

export function withTask(tasks: IssueTasks, added: TrackerLink): IssueTasks {
  return { ...tasks, links: [...tasks.links.filter((link) => link.id !== added.id), added] };
}

export function existingTask(error: unknown): TrackerLink | null {
  if (!(error instanceof ApiError) || error.status !== 409) {
    return null;
  }
  return (error.body as { link?: TrackerLink } | null)?.link ?? null;
}

export function taskFailure(error: unknown): TaskFailure | null {
  if (!(error instanceof ApiError) || error.status !== 502) {
    return null;
  }
  const body = error.body as { reply?: unknown; may_exist?: unknown } | null;
  if (typeof body?.may_exist !== "boolean") {
    return null;
  }
  return { message: error.message, reply: typeof body.reply === "string" ? body.reply : "", mayExist: body.may_exist };
}
