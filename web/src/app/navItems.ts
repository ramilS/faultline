import {
  BellRing,
  Bot,
  Bug,
  Boxes,
  FileKey,
  Filter,
  KeyRound,
  LayoutGrid,
  ListFilter,
  Settings,
  Settings2,
  ShieldCheck,
  Ticket,
  Users,
  UsersRound,
  type LucideIcon
} from "lucide-react";

import type { UserRole } from "@/api";

export const INSTANCE_SCRUBBING_LABEL = "Data scrubbing for all projects";

export interface NavItem {
  readonly to: string;
  readonly label: string;
  readonly icon: LucideIcon;
  /** Exact matching, so /projects does not stay highlighted inside a project. */
  readonly end?: boolean;
}

export function globalNavItems(): readonly NavItem[] {
  return [
    { to: "/issues", label: "All issues", icon: Bug, end: true },
    { to: "/projects", label: "Projects", icon: LayoutGrid, end: true },
    { to: "/settings/assistants", label: "AI assistants", icon: Bot }
  ];
}

/**
 * Instance-wide screens. Filtered by role rather than left to a failed
 * request: a member must never see a link to a screen the server will 403.
 */
export function administrationNavItems(role: UserRole): readonly NavItem[] {
  if (role !== "owner") {
    return [];
  }
  return [
    { to: "/settings/users", label: "Users", icon: Users },
    { to: "/settings/groups", label: "Groups", icon: UsersRound },
    { to: "/settings/data-scrubbing", label: "Data scrubbing", icon: ShieldCheck },
    { to: "/settings/notifications", label: "Notifications", icon: BellRing },
    { to: "/settings/trackers", label: "Issue trackers", icon: Ticket },
    { to: "/settings/sso", label: "Single sign-on", icon: KeyRound }
  ];
}

/**
 * Navigation scoped to a project. Shared by the desktop sidebar and the
 * mobile menu so the two cannot drift apart.
 */
export function projectNavItems(slug: string): readonly NavItem[] {
  return [
    { to: `/${slug}/issues`, label: "Issues", icon: Bug },
    { to: `/${slug}/settings`, label: "Settings", icon: Settings }
  ];
}

/**
 * The project settings screens. Inbound filters, notifications and issue
 * trackers are owner-only on the server, reads included, so a member gets no link to them.
 */
export function projectSettingsNavItems(slug: string, role: UserRole): readonly NavItem[] {
  const items: NavItem[] = [
    { to: `/${slug}/settings/keys`, label: "Ingest keys", icon: KeyRound },
    { to: `/${slug}/settings/artifact-tokens`, label: "Artifact tokens", icon: FileKey },
    { to: `/${slug}/settings/artifacts`, label: "Artifacts", icon: Boxes },
    { to: `/${slug}/settings/grouping`, label: "Grouping rules", icon: ListFilter },
    { to: `/${slug}/settings/data-scrubbing`, label: "Data scrubbing", icon: ShieldCheck }
  ];
  if (role === "owner") {
    items.push({ to: `/${slug}/settings/inbound-filters`, label: "Inbound filters", icon: Filter });
    items.push({ to: `/${slug}/settings/notifications`, label: "Notifications", icon: BellRing });
    items.push({ to: `/${slug}/settings/trackers`, label: "Issue trackers", icon: Ticket });
  }
  items.push({ to: `/${slug}/settings/general`, label: "General", icon: Settings2 });
  return items;
}
