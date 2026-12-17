import { Loader2, TriangleAlert, Unlink } from "lucide-react";

import type { TrackerLink } from "@/api";
import { TrackerIcon } from "@/components/TrackerIcon";
import { Button } from "@/components/ui/button";

import { taskHref, taskLabel, taskPlace } from "./taskLinks";

interface LinkedTaskProps {
  link: TrackerLink;
  onUnlink: (link: TrackerLink) => void;
  onSettle: (link: TrackerLink) => void;
}

export function LinkedTask({ link, onUnlink, onSettle }: LinkedTaskProps) {
  if (link.stale) {
    return (
      <Button type="button" variant="outline" size="sm" className="max-w-full" onClick={() => onSettle(link)}>
        <TriangleAlert className="text-level-warning" aria-hidden="true" />
        <span className="truncate">Task in {taskPlace(link)} was interrupted…</span>
      </Button>
    );
  }
  if (link.state === "pending") {
    return (
      <span role="status" className="text-muted-foreground inline-flex h-8 max-w-full items-center gap-2 px-2 text-sm">
        <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
        <span className="truncate">Creating task in {taskPlace(link)}…</span>
      </span>
    );
  }
  const href = taskHref(link);
  const label = taskLabel(link);
  return (
    <span className="inline-flex h-8 max-w-full items-center rounded-md border pl-2.5 text-sm">
      {href === null ? (
        <span className="inline-flex min-w-0 items-center gap-2">
          <TaskName link={link} label={label} />
        </span>
      ) : (
        <a
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          title={href}
          className="inline-flex min-w-0 items-center gap-2 rounded-sm underline-offset-2 hover:underline"
        >
          <TaskName link={link} label={label} />
          <span className="sr-only"> (opens in a new tab)</span>
        </a>
      )}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="text-muted-foreground ml-1"
        aria-label={`Unlink ${label}`}
        onClick={() => onUnlink(link)}
      >
        <Unlink className="size-3.5" aria-hidden="true" />
      </Button>
    </span>
  );
}

function TaskName({ link, label }: { link: TrackerLink; label: string }) {
  return (
    <>
      <TrackerIcon kind={link.kind} icon={link.icon} />
      <span className="max-w-64 truncate font-medium">{label}</span>
      {link.integration_name !== "" && <span className="text-muted-foreground max-w-32 truncate text-xs">{link.integration_name}</span>}
    </>
  );
}
