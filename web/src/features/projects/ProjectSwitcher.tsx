import { Check, ChevronsUpDown, Inbox, Plus } from "lucide-react";
import { ProjectIdentity } from "@/features/projects/ProjectIdentity";
import { useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator } from "@/components/ui/command";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSession } from "@/features/auth/SessionProvider";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { pathInProject } from "@/lib/projectSlug";
import { cn } from "@/lib/utils";

function namesUsedMoreThanOnce(projects: readonly { readonly name: string }[]): ReadonlySet<string> {
  const seen = new Set<string>();
  const shared = new Set<string>();
  for (const { name } of projects) {
    if (seen.has(name)) shared.add(name);
    seen.add(name);
  }
  return shared;
}

interface ProjectSwitcherProps {
  readonly scope: string | null;
}

export function ProjectSwitcher({ scope }: ProjectSwitcherProps) {
  const { state } = useProjects();
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);

  const projects = state.status === "ready" ? state.projects : [];
  const active = projects.find((project) => project.slug === scope);
  const sharedNames = namesUsedMoreThanOnce(projects);

  const goTo = (path: string) => {
    setOpen(false);
    void navigate(path);
  };

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            aria-label="Switch project"
            className="w-full justify-between font-normal"
          >
            <span className="flex min-w-0 items-center gap-2">
              {scope === null ? (
                <>
                  <Inbox className="text-muted-foreground size-4 shrink-0" aria-hidden="true" />
                  <span className="truncate">All projects</span>
                </>
              ) : (
                <>
                  <ProjectIdentity project={active ?? {}} />
                  <span className="truncate" title={active?.name}>
                    {active?.name ?? "Select project"}
                  </span>
                  {active !== undefined && sharedNames.has(active.name) && (
                    <span className="text-muted-foreground font-mono text-xs">{active.slug}</span>
                  )}
                </>
              )}
            </span>
            <ChevronsUpDown className="text-muted-foreground size-4 shrink-0" aria-hidden="true" />
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-(--radix-popover-trigger-width) p-0" align="start">
          <Command>
            <CommandInput placeholder="Find project…" />
            <CommandList>
              <CommandEmpty>No project matches.</CommandEmpty>
              <CommandGroup>
                {projects.length !== 1 && (
                  <CommandItem value="All projects" onSelect={() => goTo("/issues")}>
                    <Check className={cn("size-4", scope === null ? "opacity-100" : "opacity-0")} />
                    <Inbox aria-hidden="true" />
                    All projects
                  </CommandItem>
                )}
                {projects.map((project) => (
                  <CommandItem
                    key={project.id}
                    value={`${project.name} ${project.slug}`}
                    onSelect={() => goTo(pathInProject(pathname, project.slug))}
                  >
                    <Check className={cn("size-4", project.slug === scope ? "opacity-100" : "opacity-0")} />
                    <ProjectIdentity project={project} />
                    <span className="truncate">{project.name}</span>
                    {sharedNames.has(project.name) && (
                      <span className="text-muted-foreground ml-auto font-mono text-xs">{project.slug}</span>
                    )}
                  </CommandItem>
                ))}
              </CommandGroup>
              {isOwner && (
                <>
                  <CommandSeparator />
                  <CommandGroup>
                    <CommandItem
                      onSelect={() => {
                        setOpen(false);
                        setCreating(true);
                      }}
                    >
                      <Plus aria-hidden="true" />
                      New project
                    </CommandItem>
                  </CommandGroup>
                </>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
      {isOwner && <CreateProjectDialog open={creating} onOpenChange={setCreating} />}
    </>
  );
}
