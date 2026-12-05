import { useCallback } from "react";

import type { Project } from "@/api";
import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { CheckboxField } from "@/features/settings/CheckboxField";
import { useAsyncResource } from "@/hooks/useAsyncResource";

interface ProjectScopeFieldProps {
  allProjects: boolean;
  projects: string[];
  error: string | null;
  onChange: (changes: { allProjects?: boolean; projects?: string[] }) => void;
}

export function ProjectScopeField({ allProjects, projects, error, onChange }: ProjectScopeFieldProps) {
  const { state, reload } = useAsyncResource<Project[]>(useCallback(() => api.listProjects(), []));
  const toggle = (slug: string, checked: boolean) =>
    onChange({ projects: checked ? [...projects, slug] : projects.filter((listed) => listed !== slug) });

  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Projects</legend>
      <CheckboxField
        id="channel-all-projects"
        label="All projects, including ones created later"
        checked={allProjects}
        onChange={(checked) => onChange({ allProjects: checked })}
      />
      {!allProjects && state.status === "loading" && <p className="text-muted-foreground text-xs">Loading projects…</p>}
      {!allProjects && state.status === "failed" && (
        <p role="alert" className="text-destructive text-xs">
          Could not load the projects: {state.message}{" "}
          <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs" onClick={() => void reload()}>
            Retry
          </Button>
        </p>
      )}
      {!allProjects && state.status === "ready" && (
        <div className="grid gap-2 pl-6 sm:grid-cols-2">
          {state.value.map((project) => (
            <CheckboxField
              key={project.slug}
              id={`channel-project-${project.slug}`}
              label={project.name}
              checked={projects.includes(project.slug)}
              onChange={(checked) => toggle(project.slug, checked)}
            />
          ))}
        </div>
      )}
      {error !== null && (
        <p role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </fieldset>
  );
}
