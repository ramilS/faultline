import { Navigate, useParams } from "react-router-dom";

import { NotFoundPage } from "@/app/NotFoundPage";
import { PageHeader } from "@/components/PageHeader";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { useProjectName } from "@/features/projects/useProjectName";
import { ArtifactsCard } from "@/features/settings/ArtifactsCard";
import { ArtifactTokensCard } from "@/features/settings/ArtifactTokensCard";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export function DebugFilesPage() {
  const { slug } = useParams<{ slug: string }>();
  return slug === undefined ? <Navigate to="/projects" replace /> : <DebugFilesScreen slug={slug} />;
}

function DebugFilesScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Debug files · ${useProjectName(slug)}`);
  const { state } = useProjects();

  if (state.status === "ready" && !state.projects.some((project) => project.slug === slug)) {
    return <NotFoundPage />;
  }

  return (
    <>
      <PageHeader title="Debug files" description="Source maps, ProGuard mappings and native symbols make stack traces readable." />
      <div className="space-y-4 p-4 sm:p-6">
        <ArtifactTokensCard slug={slug} />
        <ArtifactsCard slug={slug} />
      </div>
    </>
  );
}
