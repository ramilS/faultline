import { NavLink, Outlet, useParams } from "react-router-dom";

import { projectSettingsNavItems } from "@/app/navItems";
import { useSession } from "@/features/auth/SessionProvider";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { cn } from "@/lib/utils";

function linkClasses({ isActive }: { isActive: boolean }): string {
  return cn(
    "flex shrink-0 items-center gap-2 rounded-md px-2.5 py-1.5 text-sm whitespace-nowrap transition-colors",
    isActive
      ? "bg-accent text-accent-foreground font-medium"
      : "text-muted-foreground hover:bg-accent/60 hover:text-foreground"
  );
}

export function ProjectSettingsLayout() {
  const { slug = "" } = useParams();
  const { session } = useSession();
  const { state: projects } = useProjects();
  const known = projects.status === "ready" && projects.projects.some((project) => project.slug === slug);
  const items = known && session.state === "authenticated" ? projectSettingsNavItems(slug, session.user.role) : [];

  return (
    <div className="flex min-w-0 flex-1 flex-col lg:flex-row">
      {items.length > 0 && (
        <nav
          aria-label="Project settings"
          className="flex gap-1 overflow-x-auto border-b p-2 lg:sticky lg:top-0 lg:h-dvh lg:w-52 lg:shrink-0 lg:flex-col lg:self-start lg:overflow-y-auto lg:border-r lg:border-b-0 lg:p-3"
        >
          {items.map((item) => (
            <NavLink key={item.to} to={item.to} className={linkClasses}>
              <item.icon className="size-4 shrink-0" aria-hidden="true" />
              {item.label}
            </NavLink>
          ))}
        </nav>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <Outlet />
      </div>
    </div>
  );
}
