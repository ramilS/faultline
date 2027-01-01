import { ArrowLeft } from "lucide-react";
import { Link, NavLink } from "react-router-dom";

import { issuesPath, type NavItem, type SettingsArea } from "@/app/navItems";
import { cn } from "@/lib/utils";

const LINK_CLASSES = "flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm transition-colors";
const IDLE_CLASSES = "text-muted-foreground hover:bg-accent/60 hover:text-foreground";

function navClasses({ isActive }: { isActive: boolean }): string {
  return cn(LINK_CLASSES, isActive ? "bg-accent text-accent-foreground" : IDLE_CLASSES);
}

export function NavLinks({ items }: { readonly items: readonly NavItem[] }) {
  return (
    <div className="flex flex-col gap-0.5">
      {items.map((item) => (
        <NavLink key={item.to} to={item.to} end={item.end} className={navClasses}>
          <item.icon className="size-4 shrink-0" aria-hidden="true" />
          {item.label}
        </NavLink>
      ))}
    </div>
  );
}

interface SettingsNavProps {
  readonly area: SettingsArea;
  readonly scope: string | null;
}

export function SettingsNav({ area, scope }: SettingsNavProps) {
  return (
    <>
      <Link to={issuesPath(scope)} className={cn(LINK_CLASSES, IDLE_CLASSES)}>
        <ArrowLeft className="size-4 shrink-0" aria-hidden="true" />
        Back to issues
      </Link>
      <p className="px-2.5 text-sm font-semibold">{area.label}</p>
      {area.groups.map((group) => (
        <div key={group.label}>
          {group.label !== null && (
            <p className="text-muted-foreground mb-1 px-2.5 text-xs font-medium">{group.label}</p>
          )}
          <NavLinks items={group.items} />
        </div>
      ))}
    </>
  );
}
