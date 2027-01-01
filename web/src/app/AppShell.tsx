import { Outlet, useLocation } from "react-router-dom";

import { MobileNav } from "@/app/MobileNav";
import { administrationNavItems, globalNavItems, scopeNavItems, settingsAreaAt } from "@/app/navItems";
import { SettingsSectionSelect } from "@/app/SettingsSectionSelect";
import { NavLinks, SettingsNav } from "@/app/SidebarNav";
import { UserMenu } from "@/app/UserMenu";
import { Toaster } from "@/components/ui/sonner";
import { useSession } from "@/features/auth/SessionProvider";
import { ProjectSwitcher } from "@/features/projects/ProjectSwitcher";
import { useNavigationScope } from "@/features/projects/useNavigationScope";
import { useTheme } from "@/features/theme/ThemeProvider";

export function AppShell() {
  const { session } = useSession();
  const { resolved } = useTheme();
  const { pathname } = useLocation();
  const scope = useNavigationScope();
  const role = session.state === "authenticated" ? session.user.role : "member";
  const area = settingsAreaAt(pathname, scope, role);
  const inAdministration = area?.kind === "administration";
  const administration = inAdministration ? [] : administrationNavItems(role);

  return (
    <div className="flex min-h-dvh">
      <aside className="bg-card/40 sticky top-0 hidden h-dvh w-60 shrink-0 flex-col self-start border-r lg:flex">
        <div className="flex shrink-0 flex-col gap-3 p-3">
          <span className="px-2.5 pt-1 text-sm font-semibold tracking-tight">Polundra</span>
          {!inAdministration && <ProjectSwitcher scope={scope} />}
        </div>

        <nav className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-3 pb-3" aria-label={area?.label ?? "Main"}>
          {area === null ? (
            <>
              <NavLinks items={scopeNavItems(scope)} />
              <NavLinks items={globalNavItems()} />
            </>
          ) : (
            <SettingsNav area={area} scope={scope} />
          )}
        </nav>

        <div className="flex shrink-0 flex-col gap-0.5 border-t p-3">
          <NavLinks items={administration} />
          <UserMenu className="w-full justify-start gap-2.5 px-2.5" />
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <div className="bg-background/80 sticky top-0 z-20 flex h-(--app-top-bar-height) items-center gap-2 border-b px-4 backdrop-blur sm:px-6 lg:hidden">
          <span className="text-sm font-semibold tracking-tight max-sm:sr-only">Polundra</span>
          <div className="min-w-0 flex-1">
            {inAdministration ? (
              <span className="block truncate text-sm font-medium">{area.label}</span>
            ) : (
              <ProjectSwitcher scope={scope} />
            )}
          </div>
          <UserMenu className="max-w-48" />
          <MobileNav scope={scope} />
        </div>
        {area !== null && (
          <div className="border-b p-2 lg:hidden">
            <SettingsSectionSelect groups={area.groups} />
          </div>
        )}

        <Outlet />
      </div>

      <Toaster theme={resolved} />
    </div>
  );
}
