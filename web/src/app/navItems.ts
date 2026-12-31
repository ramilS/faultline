import {
  BellRing,
  Bot,
  Bug,
  Boxes,
  Filter,
  Inbox,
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

export interface NavGroup {
  readonly label: string | null;
  readonly items: readonly NavItem[];
}

export function globalNavItems(): readonly NavItem[] {
  return [
    { to: "/issues", label: "All issues", icon: Inbox, end: true },
    { to: "/projects", label: "Projects", icon: LayoutGrid, end: true },
    { to: "/settings/assistants", label: "AI assistants", icon: Bot }
  ];
}

/**
 * Owner-only screens. Filtered by role rather than left to a failed
 * request: a member must never see a link to a screen the server will 403.
 */
export function administrationNavGroups(role: UserRole): readonly NavGroup[] {
  if (role !== "owner") {
    return [];
  }
  return [
    {
      label: "Administration",
      items: [
        { to: "/settings/users", label: "Users", icon: Users },
        { to: "/settings/groups", label: "Groups", icon: UsersRound },
        { to: "/settings/sso", label: "Single sign-on", icon: KeyRound }
      ]
    },
    {
      label: "For all projects",
      items: [
        { to: "/settings/data-scrubbing", label: "Data scrubbing", icon: ShieldCheck },
        { to: "/settings/notifications", label: "Notifications", icon: BellRing },
        { to: "/settings/trackers", label: "Issue trackers", icon: Ticket }
      ]
    }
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
 * The project settings screens. Notifications and issue trackers are owner-only
 * on the server, reads included, so a member gets no link to them.
 */
export function projectSettingsNavGroups(slug: string, role: UserRole): readonly NavGroup[] {
  const groups: NavGroup[] = [
    { label: null, items: [{ to: `/${slug}/settings/general`, label: "General", icon: Settings2 }] },
    {
      label: "Setup",
      items: [
        { to: `/${slug}/settings/keys`, label: "SDK setup & keys", icon: KeyRound },
        { to: `/${slug}/settings/debug-files`, label: "Debug files", icon: Boxes }
      ]
    },
    {
      label: "Event processing",
      items: [
        { to: `/${slug}/settings/filters`, label: "Filters & limits", icon: Filter },
        { to: `/${slug}/settings/grouping`, label: "Grouping rules", icon: ListFilter },
        { to: `/${slug}/settings/data-scrubbing`, label: "Data scrubbing", icon: ShieldCheck }
      ]
    }
  ];
  if (role === "owner") {
    groups.push({
      label: "Integrations",
      items: [
        { to: `/${slug}/settings/notifications`, label: "Notifications", icon: BellRing },
        { to: `/${slug}/settings/trackers`, label: "Issue trackers", icon: Ticket }
      ]
    });
  }
  return groups;
}
