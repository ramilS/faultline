import { Menu } from "lucide-react";
import { Fragment } from "react";
import { useNavigate } from "react-router-dom";

import type { Project } from "@/api";
import { administrationNavGroups, globalNavItems, projectNavItems, type NavItem } from "@/app/navItems";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { useSession } from "@/features/auth/SessionProvider";

interface MobileNavProps {
  readonly project: Project | undefined;
}

interface MenuGroupProps {
  readonly label?: string;
  readonly items: readonly NavItem[];
}

function MenuGroup({ label, items }: MenuGroupProps) {
  const navigate = useNavigate();
  return (
    <DropdownMenuGroup>
      {label !== undefined && (
        <DropdownMenuLabel className="text-muted-foreground truncate text-xs font-medium">{label}</DropdownMenuLabel>
      )}
      {items.map((item) => (
        <DropdownMenuItem key={item.to} onSelect={() => void navigate(item.to)}>
          <item.icon className="size-4" aria-hidden="true" />
          {item.label}
        </DropdownMenuItem>
      ))}
    </DropdownMenuGroup>
  );
}

export function MobileNav({ project }: MobileNavProps) {
  const { session } = useSession();
  const scoped = project === undefined ? [] : projectNavItems(project.slug);
  const administration = session.state === "authenticated" ? administrationNavGroups(session.user.role) : [];

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Open navigation menu">
          <Menu className="size-4" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-(--radix-dropdown-menu-content-available-height) w-56 overflow-y-auto">
        <MenuGroup items={globalNavItems()} />
        {scoped.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <MenuGroup label={project?.name} items={scoped} />
          </>
        )}
        {administration.map((group) => (
          <Fragment key={group.label}>
            <DropdownMenuSeparator />
            <MenuGroup label={group.label ?? undefined} items={group.items} />
          </Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
