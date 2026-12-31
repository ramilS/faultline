interface ProjectScope {
  readonly all_projects: boolean;
  readonly projects: readonly string[];
}

export function servesProject(shared: ProjectScope & { readonly enabled: boolean }, slug: string): boolean {
  return shared.enabled && (shared.all_projects || shared.projects.includes(slug));
}

export function describeProjects(scope: ProjectScope): string | null {
  if (scope.all_projects) {
    return "All projects";
  }
  return scope.projects.length > 0 ? scope.projects.join(", ") : null;
}
