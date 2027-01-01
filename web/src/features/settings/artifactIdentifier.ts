import type { ProjectArtifact } from "@/api";

export function artifactIdentifier(artifact: ProjectArtifact): string {
  return artifact.type === "proguard_mapping" ? artifact.mapping_uuid : `sha256:${artifact.content_sha256}`;
}
