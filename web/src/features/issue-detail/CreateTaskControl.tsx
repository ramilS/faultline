import { ChevronDown, Loader2, Ticket } from "lucide-react";

import type { TrackerChoice } from "@/api";
import { TrackerIcon } from "@/components/TrackerIcon";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";

const SCOPES: readonly { scope: TrackerChoice["scope"]; label: string }[] = [
  { scope: "project", label: "This project's trackers" },
  { scope: "instance", label: "Trackers for all projects" }
];

interface CreateTaskControlProps {
  trackers: readonly TrackerChoice[];
  creatingIn: TrackerChoice | null;
  onCreate: (tracker: TrackerChoice) => void;
}

export function CreateTaskControl({ trackers, creatingIn, onCreate }: CreateTaskControlProps) {
  if (creatingIn !== null) {
    return (
      <Button type="button" variant="outline" size="sm" className="max-w-full" disabled aria-busy="true">
        <Loader2 className="animate-spin motion-reduce:animate-none" aria-hidden="true" />
        <span className="truncate">Creating task in {creatingIn.name}…</span>
      </Button>
    );
  }
  const [only, ...others] = trackers;
  if (only === undefined) {
    return null;
  }
  if (others.length === 0) {
    return (
      <Button type="button" variant="outline" size="sm" className="max-w-full" onClick={() => onCreate(only)}>
        <TrackerIcon kind={only.kind} icon={only.icon} />
        <span className="truncate">Create task in {only.name}</span>
      </Button>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" size="sm">
          <Ticket aria-hidden="true" />
          Create task
          <ChevronDown className="text-muted-foreground" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-72 max-w-72 min-w-56 overflow-y-auto">
        {SCOPES.map(({ scope, label }) => (
          <TrackerGroup key={scope} label={label} trackers={trackers.filter((tracker) => tracker.scope === scope)} onCreate={onCreate} />
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

interface TrackerGroupProps {
  label: string;
  trackers: readonly TrackerChoice[];
  onCreate: (tracker: TrackerChoice) => void;
}

function TrackerGroup({ label, trackers, onCreate }: TrackerGroupProps) {
  if (trackers.length === 0) {
    return null;
  }
  return (
    <DropdownMenuGroup aria-label={label}>
      <DropdownMenuLabel className="text-muted-foreground text-xs">{label}</DropdownMenuLabel>
      {trackers.map((tracker) => (
        <DropdownMenuItem key={tracker.id} onSelect={() => onCreate(tracker)}>
          <TrackerIcon kind={tracker.kind} icon={tracker.icon} />
          <span className="truncate">{tracker.name}</span>
        </DropdownMenuItem>
      ))}
    </DropdownMenuGroup>
  );
}
