import { useEffect } from "react";
import { matchPath, useLocation } from "react-router-dom";

import { useProjects } from "@/features/projects/ProjectsProvider";
import { readLastProject, writeLastProject } from "@/lib/lastProject";
import { projectSlugFromPath } from "@/lib/projectSlug";
import { browserStorage } from "@/lib/theme";

export function useNavigationScope(): string | null {
  const { pathname } = useLocation();
  const { state } = useProjects();
  const slug = projectSlugFromPath(pathname);
  const onAllIssues = matchPath("/issues", pathname) !== null;
  const loaded = state.status === "ready" ? state.projects : null;
  const reachable = (candidate: string) => loaded === null || loaded.some((project) => project.slug === candidate);
  const opened = slug !== null && loaded !== null && reachable(slug) ? slug : null;

  useEffect(() => {
    if (opened !== null || onAllIssues) {
      writeLastProject(browserStorage(), opened);
    }
  }, [opened, onAllIssues]);

  if (slug !== null) {
    return reachable(slug) ? slug : null;
  }
  if (onAllIssues) {
    return null;
  }
  const last = readLastProject(browserStorage());
  if (last !== null && reachable(last)) {
    return last;
  }
  return loaded?.length === 1 ? loaded[0].slug : null;
}
