import { NavLink, Outlet, useLocation, useNavigate, useParams } from "react-router-dom";

import { projectSettingsNavGroups, type NavGroup } from "@/app/navItems";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useSession } from "@/features/auth/SessionProvider";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { cn } from "@/lib/utils";

function linkClasses({ isActive }: { isActive: boolean }): string {
  return cn(
    "flex items-center gap-2 rounded-md px-2.5 py-1.5 text-sm transition-colors",
    isActive ? "bg-accent text-accent-foreground" : "text-muted-foreground hover:bg-accent/60 hover:text-foreground"
  );
}

export function ProjectSettingsLayout() {
  const { slug = "" } = useParams();
  const { session } = useSession();
  const { state: projects } = useProjects();
  const known = projects.status === "ready" && projects.projects.some((project) => project.slug === slug);
  const groups = known && session.state === "authenticated" ? projectSettingsNavGroups(slug, session.user.role) : [];

  return (
    <div className="flex min-w-0 flex-1 flex-col lg:flex-row">
      {groups.length > 0 && (
        <>
          <div className="border-b p-2 lg:hidden">
            <SectionSelect groups={groups} />
          </div>
          <nav
            aria-label="Project settings"
            className="hidden p-2 lg:sticky lg:top-0 lg:flex lg:h-dvh lg:w-52 lg:shrink-0 lg:flex-col lg:gap-4 lg:self-start lg:overflow-y-auto lg:border-r"
          >
            {groups.map((group) => (
              <div key={group.label} className="flex flex-col gap-1">
                {group.label !== null && <p className="text-muted-foreground px-2.5 text-xs font-medium">{group.label}</p>}
                {group.items.map((item) => (
                  <NavLink key={item.to} to={item.to} className={linkClasses}>
                    <item.icon className="size-4 shrink-0" aria-hidden="true" />
                    {item.label}
                  </NavLink>
                ))}
              </div>
            ))}
          </nav>
        </>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <Outlet key={slug} />
      </div>
    </div>
  );
}

function SectionSelect({ groups }: { groups: readonly NavGroup[] }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  return (
    <Select value={pathname} onValueChange={(to) => void navigate(to)}>
      <SelectTrigger aria-label="Settings section" className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {groups.map((group) => (
          <SelectGroup key={group.label}>
            {group.label !== null && <SelectLabel>{group.label}</SelectLabel>}
            {group.items.map((item) => (
              <SelectItem key={item.to} value={item.to}>
                {item.label}
              </SelectItem>
            ))}
          </SelectGroup>
        ))}
      </SelectContent>
    </Select>
  );
}
