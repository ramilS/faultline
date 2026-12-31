import { useEffect } from "react";
import { useLocation } from "react-router-dom";

import type { Project } from "@/api";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { readLastProject, writeLastProject } from "@/lib/lastProject";
import { projectSlugFromPath } from "@/lib/projectSlug";
import { browserStorage } from "@/lib/theme";

/**
 * The project whose links the navigation offers: the one on screen, or on a
 * page that belongs to no project the last one opened. A path segment is not
 * proof a project exists, so an unknown slug offers none.
 */
export function useNavigationProject(): Project | undefined {
  const slug = projectSlugFromPath(useLocation().pathname);
  const { state } = useProjects();
  const projects = state.status === "ready" ? state.projects : [];
  const open = projects.find((project) => project.slug === slug);
  const openSlug = open?.slug;

  useEffect(() => {
    if (openSlug !== undefined) {
      writeLastProject(browserStorage(), openSlug);
    }
  }, [openSlug]);

  if (slug !== null) {
    return open;
  }
  if (projects.length === 1) {
    return projects[0];
  }
  const last = readLastProject(browserStorage());
  return projects.find((project) => project.slug === last);
}
