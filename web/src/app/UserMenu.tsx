import { LogOut, UserCircle } from "lucide-react";
import { useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { useSession } from "@/features/auth/SessionProvider";
import { useTheme } from "@/features/theme/ThemeProvider";
import { THEME_ICONS, THEME_LABELS, ThemeRadioGroup } from "@/features/theme/ThemeToggle";
import { cn } from "@/lib/utils";

export function UserMenu({ className }: { readonly className?: string }) {
  const { session, signOut } = useSession();
  const navigate = useNavigate();
  const { preference, setPreference } = useTheme();
  const ThemeIcon = THEME_ICONS[preference];

  if (session.state !== "authenticated") {
    return null;
  }

  const { user } = session;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="sm" className={cn("text-muted-foreground hover:text-foreground", className)}>
          <UserCircle className="size-4 shrink-0" aria-hidden="true" />
          <span className="hidden truncate sm:inline">{user.name}</span>
          <span className="sr-only sm:hidden">Account menu</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        <DropdownMenuLabel className="font-normal">
          <p className="truncate text-sm font-medium">{user.name}</p>
          <p className="text-muted-foreground truncate text-xs">{user.email}</p>
        </DropdownMenuLabel>

        <DropdownMenuSeparator />

        <DropdownMenuItem onSelect={() => void navigate("/settings/account")}>
          <UserCircle className="size-4" aria-hidden="true" />
          My account
        </DropdownMenuItem>
        <DropdownMenuSub>
          <DropdownMenuSubTrigger aria-label={`Colour scheme: ${THEME_LABELS[preference]}`}>
            <ThemeIcon className="size-4" aria-hidden="true" />
            Theme: {THEME_LABELS[preference]}
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="w-40">
            <ThemeRadioGroup preference={preference} onSelect={setPreference} />
          </DropdownMenuSubContent>
        </DropdownMenuSub>

        <DropdownMenuSeparator />

        <DropdownMenuItem onSelect={() => void signOut()}>
          <LogOut className="size-4" aria-hidden="true" />
          Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
