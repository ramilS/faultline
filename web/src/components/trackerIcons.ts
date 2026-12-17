import {
  Briefcase,
  Bug,
  CircleDot,
  ClipboardList,
  Flag,
  Inbox,
  LifeBuoy,
  ListChecks,
  Rocket,
  SquareKanban,
  Tag,
  Ticket,
  Wrench,
  type LucideIcon
} from "lucide-react";

export const DEFAULT_TRACKER_ICON = "ticket";

export const TRACKER_ICONS: ReadonlyMap<string, { label: string; icon: LucideIcon }> = new Map([
  [DEFAULT_TRACKER_ICON, { label: "Ticket", icon: Ticket }],
  ["bug", { label: "Bug", icon: Bug }],
  ["square-kanban", { label: "Board", icon: SquareKanban }],
  ["list-checks", { label: "Checklist", icon: ListChecks }],
  ["clipboard-list", { label: "Clipboard", icon: ClipboardList }],
  ["circle-dot", { label: "Dot", icon: CircleDot }],
  ["flag", { label: "Flag", icon: Flag }],
  ["tag", { label: "Tag", icon: Tag }],
  ["inbox", { label: "Inbox", icon: Inbox }],
  ["briefcase", { label: "Briefcase", icon: Briefcase }],
  ["life-buoy", { label: "Life buoy", icon: LifeBuoy }],
  ["rocket", { label: "Rocket", icon: Rocket }],
  ["wrench", { label: "Wrench", icon: Wrench }]
]);

export function isHexColor(color: string): boolean {
  return /^#[0-9a-f]{6}$/i.test(color);
}
