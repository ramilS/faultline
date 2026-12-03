import { Menu } from "lucide-react";
import { useNavigate } from "react-router-dom";

import { administrationNavItems, globalNavItems, projectNavItems, type NavItem } from "@/app/navItems";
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
  readonly slug: string | null;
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

export function MobileNav({ slug }: MobileNavProps) {
  const { session } = useSession();
  const scoped = slug === null ? [] : projectNavItems(slug);
  const administration = session.state === "authenticated" ? administrationNavItems(session.user.role) : [];

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Open navigation menu">
          <Menu className="size-4" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        <MenuGroup items={globalNavItems()} />
        {scoped.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <MenuGroup label="Project" items={scoped} />
          </>
        )}
        {administration.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <MenuGroup label="Administration" items={administration} />
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
