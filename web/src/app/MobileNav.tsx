import { Menu } from "lucide-react";
import { useNavigate } from "react-router-dom";

import { globalNavItems, projectNavItems } from "@/app/navItems";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useSession } from "@/features/auth/SessionProvider";

interface MobileNavProps {
  readonly slug: string | null;
}

export function MobileNav({ slug }: MobileNavProps) {
  const { session } = useSession();
  const navigate = useNavigate();
  const global = session.state === "authenticated" ? globalNavItems(session.user.role) : [];
  const scoped = slug === null || session.state !== "authenticated" ? [] : projectNavItems(slug, session.user.role);
  const items = [...global, ...scoped];

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Open navigation menu">
          <Menu className="size-4" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        {items.map((item) => (
          <DropdownMenuItem key={item.to} onSelect={() => void navigate(item.to)}>
            <item.icon className="size-4" aria-hidden="true" />
            {item.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
