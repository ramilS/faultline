import type { ReactNode } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";

import { MobileNav } from "@/app/MobileNav";
import { administrationNavItems, globalNavItems, projectNavItems, type NavItem } from "@/app/navItems";
import { UserMenu } from "@/app/UserMenu";
import { Toaster } from "@/components/ui/sonner";
import { useSession } from "@/features/auth/SessionProvider";
import { ProjectSwitcher } from "@/features/projects/ProjectSwitcher";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { useTheme } from "@/features/theme/ThemeProvider";
import { projectSlugFromPath } from "@/lib/projectSlug";
import { cn } from "@/lib/utils";

function navClasses({ isActive }: { isActive: boolean }): string {
  return cn(
    "flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm transition-colors",
    isActive
      ? "bg-accent text-accent-foreground font-medium"
      : "text-muted-foreground hover:bg-accent/60 hover:text-foreground"
  );
}

function NavGroupHeading({ children }: { readonly children: ReactNode }) {
  return <p className="text-muted-foreground mt-4 mb-1 truncate px-2.5 text-xs font-medium first:mt-0">{children}</p>;
}

function NavLinks({ items }: { items: readonly NavItem[] }) {
  return (
    <>
      {items.map((item) => (
        <NavLink key={item.to} to={item.to} end={item.end} className={navClasses}>
          <item.icon className="size-4 shrink-0" aria-hidden="true" />
          {item.label}
        </NavLink>
      ))}
    </>
  );
}

export function AppShell() {
  const candidateSlug = projectSlugFromPath(useLocation().pathname);
  const { session } = useSession();
  const { state: projects } = useProjects();
  const { resolved } = useTheme();

  // A path segment is not proof a project exists: /nonexistent-route parses as
  // a slug and would otherwise render Issues and settings links for nothing.
  // Scoped navigation waits until the project list confirms the slug.
  const project =
    candidateSlug !== null && projects.status === "ready"
      ? projects.projects.find((candidate) => candidate.slug === candidateSlug)
      : undefined;
  const slug = project?.slug ?? null;

  const scoped = slug === null ? [] : projectNavItems(slug);
  const administration = session.state === "authenticated" ? administrationNavItems(session.user.role) : [];

  return (
    <div className="flex min-h-dvh">
      <aside className="bg-card/40 sticky top-0 hidden h-dvh w-60 shrink-0 flex-col self-start border-r lg:flex">
        <div className="flex h-12 shrink-0 items-center border-b px-5">
          <span className="text-sm font-semibold tracking-tight">Faultline</span>
        </div>

        <nav className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-3" aria-label="Main">
          <NavLinks items={globalNavItems()} />
          {scoped.length > 0 && (
            <>
              <NavGroupHeading>{project?.name}</NavGroupHeading>
              <NavLinks items={scoped} />
            </>
          )}
          {administration.length > 0 && (
            <div className="mt-auto flex flex-col gap-0.5 pt-4">
              <NavGroupHeading>Administration</NavGroupHeading>
              <NavLinks items={administration} />
            </div>
          )}
        </nav>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <div className="bg-background/80 sticky top-0 z-20 flex h-(--app-top-bar-height) items-center gap-2 border-b px-4 backdrop-blur sm:px-6 lg:static lg:h-12">
          <span className="text-sm font-semibold tracking-tight lg:hidden">Faultline</span>
          <div className="min-w-0 flex-1 lg:max-w-64">
            <ProjectSwitcher />
          </div>
          <div className="ml-auto flex items-center gap-2">
            <UserMenu />
            <div className="lg:hidden">
              <MobileNav slug={slug} />
            </div>
          </div>
        </div>

        <Outlet />
      </div>

      <Toaster theme={resolved} />
    </div>
  );
}
