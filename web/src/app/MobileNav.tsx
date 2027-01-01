import { Menu } from "lucide-react";
import { Fragment } from "react";
import { useNavigate } from "react-router-dom";

import { administrationNavItems, globalNavItems, scopeNavItems } from "@/app/navItems";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { useSession } from "@/features/auth/SessionProvider";

export function MobileNav({ scope }: { readonly scope: string | null }) {
  const { session } = useSession();
  const navigate = useNavigate();
  const administration = session.state === "authenticated" ? administrationNavItems(session.user.role) : [];
  const groups = [scopeNavItems(scope), globalNavItems(), administration].filter((items) => items.length > 0);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Open navigation menu">
          <Menu className="size-4" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        {groups.map((items, index) => (
          <Fragment key={items[0].to}>
            {index > 0 && <DropdownMenuSeparator />}
            <DropdownMenuGroup>
              {items.map((item) => (
                <DropdownMenuItem key={item.to} onSelect={() => void navigate(item.to)}>
                  <item.icon className="size-4" aria-hidden="true" />
                  {item.label}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          </Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
