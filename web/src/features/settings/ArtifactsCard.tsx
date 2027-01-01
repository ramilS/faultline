import { Boxes } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";

import { type ArtifactPage, type ArtifactType, type ProjectArtifact } from "@/api";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { STACKED_ROWS_BELOW_MD } from "@/components/stackedTable";
import { SettingsCard } from "@/components/SettingsCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useSession } from "@/features/auth/SessionProvider";
import { artifactIdentifier } from "@/features/settings/artifactIdentifier";
import { DeleteArtifactDialog } from "@/features/settings/DeleteArtifactDialog";

type Filter = "all" | ArtifactType;
type LoadState =
  | { status: "loading" }
  | { status: "failed"; message: string }
  | { status: "ready"; page: ArtifactPage };

const TYPE_PARAM = "type";
const RELEASES_SHOWN = 3;
const ARTIFACT_TYPES: readonly ArtifactType[] = ["source_map", "proguard_mapping", "native_debug_file"];

export function ArtifactsCard({ slug }: { slug: string }) {
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const [searchParams, setSearchParams] = useSearchParams();
  const filter: Filter = ARTIFACT_TYPES.find((type) => type === searchParams.get(TYPE_PARAM)) ?? "all";
  const [state, setState] = useState<LoadState>({ status: "loading" });
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<ProjectArtifact | null>(null);
  const generation = useRef(0);

  const loadFirst = useCallback(async () => {
    const requestGeneration = ++generation.current;
    setState({ status: "loading" });
    setLoadingMore(false);
    setLoadMoreError(null);
    try {
      const page = await api.listArtifacts(slug, filter === "all" ? {} : { type: filter });
      if (generation.current !== requestGeneration) return;
      setState({ status: "ready", page });
    } catch (error) {
      if (generation.current !== requestGeneration) return;
      setState({ status: "failed", message: error instanceof Error ? error.message : "Unable to load files." });
    }
  }, [filter, slug]);

  useEffect(() => { void loadFirst(); }, [loadFirst]);

  const loadMore = async () => {
    if (state.status !== "ready" || state.page.next_cursor === null || loadingMore) return;
    const requestGeneration = generation.current;
    setLoadingMore(true);
    setLoadMoreError(null);
    try {
      const next = await api.listArtifacts(slug, { ...(filter === "all" ? {} : { type: filter }), cursor: state.page.next_cursor });
      if (generation.current !== requestGeneration) return;
      setState((current) => current.status === "ready" ? { status: "ready", page: { artifacts: [...current.page.artifacts, ...next.artifacts], next_cursor: next.next_cursor } } : current);
    } catch (error) {
      if (generation.current !== requestGeneration) return;
      setLoadMoreError(error instanceof Error ? error.message : "Unable to load more files.");
    } finally {
      if (generation.current === requestGeneration) setLoadingMore(false);
    }
  };

  const removeDeleted = async (deleted: ProjectArtifact) => {
    if (state.status !== "ready") return;
    if (state.page.artifacts.every((artifact) => artifactKey(artifact) === artifactKey(deleted))) {
      await loadFirst();
      return;
    }
    setState((current) => current.status === "ready" ? { status: "ready", page: { ...current.page, artifacts: current.page.artifacts.filter((artifact) => artifactKey(artifact) !== artifactKey(deleted)) } } : current);
  };

  const typeSelect = (
    <Select value={filter} onValueChange={(value) => setSearchParams(value === "all" ? {} : { [TYPE_PARAM]: value }, { replace: true })}>
      <SelectTrigger aria-label="File type" size="sm">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">All types</SelectItem>
        {ARTIFACT_TYPES.map((type) => (
          <SelectItem key={type} value={type}>
            {typeLabel(type)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );

  return <SettingsCard id="files" title="Files" description="A source map belongs to the release it was uploaded for. A mapping or a native file shows its release once a crash from that release has used it." action={typeSelect}>
    <div className="space-y-4">
      {state.status === "loading" && <div className="space-y-2">{[0, 1, 2].map((row) => <Skeleton key={row} className="h-16 w-full" />)}</div>}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void loadFirst()} />}
      {state.status === "ready" && state.page.artifacts.length === 0 && <EmptyState icon={Boxes} title={filter === "all" ? "No files yet" : "No files of this type"} description={emptyDescription(filter)} />}
      {state.status === "ready" && state.page.artifacts.length > 0 && <>
        <ArtifactTable artifacts={state.page.artifacts} onDeleteRequested={isOwner ? setDeleteTarget : undefined} />
        {loadMoreError !== null && <ErrorState className="py-6" title="Could not load more" message={loadMoreError} onRetry={() => void loadMore()} />}
        {state.page.next_cursor !== null && loadMoreError === null && <div className="flex justify-center"><Button variant="outline" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? "Loading…" : "Load more"}</Button></div>}
      </>}
    </div>
    <DeleteArtifactDialog slug={slug} target={deleteTarget} onClose={() => setDeleteTarget(null)} onDeleted={removeDeleted} />
  </SettingsCard>;
}

function ArtifactTable({ artifacts, onDeleteRequested }: { artifacts: readonly ProjectArtifact[]; onDeleteRequested?: (artifact: ProjectArtifact) => void }) {
  return <Table className={STACKED_ROWS_BELOW_MD}>
    <TableHeader><TableRow><TableHead>Type</TableHead><TableHead>Release</TableHead><TableHead>Identifier / references</TableHead><TableHead>Size</TableHead><TableHead>Uploaded</TableHead><TableHead>Last used</TableHead>{onDeleteRequested && <TableHead className="w-0"><span className="sr-only">Actions</span></TableHead>}</TableRow></TableHeader>
    <TableBody>{artifacts.map((artifact) => <TableRow key={artifactKey(artifact)}>
      <TableCell><Badge variant="outline">{typeLabel(artifact.type)}</Badge></TableCell>
      <TableCell className="max-w-60 whitespace-normal"><MobileLabel>Release</MobileLabel><ArtifactReleases releases={artifact.releases} /></TableCell>
      <TableCell className="max-w-xl whitespace-normal"><ArtifactIdentity artifact={artifact} /></TableCell>
      <TableCell><MobileLabel>Size</MobileLabel>{formatBytes(artifact.size_bytes)}</TableCell>
      <TableCell><MobileLabel>Uploaded</MobileLabel><RelativeTime iso={artifact.uploaded_at} /></TableCell>
      <TableCell><MobileLabel>Last used</MobileLabel>{artifact.last_used_at === null ? "—" : <RelativeTime iso={artifact.last_used_at} />}</TableCell>
      {onDeleteRequested && <TableCell className="text-right"><Button type="button" variant="outline" size="sm" aria-label={`Delete ${artifactIdentifier(artifact)}`} onClick={() => onDeleteRequested(artifact)}>Delete</Button></TableCell>}
    </TableRow>)}</TableBody>
  </Table>;
}

function MobileLabel({ children }: { children: string }) {
  return <span aria-hidden="true" className="mr-2 font-medium md:hidden">{children}</span>;
}

function ArtifactReleases({ releases }: { releases: readonly string[] }) {
  if (releases.length === 0) return <>—</>;
  const hidden = releases.slice(RELEASES_SHOWN);
  return <span className="inline-flex flex-wrap gap-1">
    {releases.slice(0, RELEASES_SHOWN).map((release) => <Badge key={release} variant="secondary" className="max-w-full break-all whitespace-normal">{release}</Badge>)}
    {hidden.length > 0 && <span className="text-muted-foreground text-xs" title={hidden.join(", ")}>+{hidden.length} more</span>}
  </span>;
}

function ArtifactIdentity({ artifact }: { artifact: ProjectArtifact }) {
  if (artifact.type === "proguard_mapping") return <code className="break-all text-xs">{artifactIdentifier(artifact)}</code>;
  if (artifact.type === "source_map") return <div className="space-y-1"><code className="break-all text-xs">{artifactIdentifier(artifact)}</code><ul className="text-muted-foreground space-y-0.5 text-xs">
    {artifact.references.map((ref, index) => <li key={`${ref.debug_id ?? ref.generated_path ?? "ref"}-${index}`}>{sourceReference(ref)}</li>)}
  </ul></div>;
  return <div className="space-y-1"><code className="break-all text-xs">{artifactIdentifier(artifact)}</code><ul className="text-muted-foreground space-y-0.5 text-xs">
    {artifact.references.map((ref) => <li key={ref.debug_id}>{ref.debug_id} ({ref.cpu_name})</li>)}
  </ul></div>;
}

function sourceReference(ref: { release?: string; generated_path?: string; debug_id?: string }) {
  if (ref.debug_id) return `Debug ID ${ref.debug_id}`;
  return `${ref.generated_path ?? "Unknown path"} in ${ref.release ?? "an unknown release"}`;
}

function artifactKey(artifact: ProjectArtifact) { return `${artifact.type}:${artifact.id}`; }
function typeLabel(type: ArtifactType) { return type === "source_map" ? "Source map" : type === "proguard_mapping" ? "ProGuard / R8" : "Native debug file"; }
function formatBytes(bytes: number) { if (bytes < 1024) return `${bytes} B`; const units = ["KB", "MB", "GB"]; let value = bytes / 1024; let unit = units[0]; for (let index = 1; index < units.length && value >= 1024; index++) { value /= 1024; unit = units[index]; } return `${value.toFixed(value >= 10 ? 0 : 1)} ${unit}`; }
function emptyDescription(filter: Filter) { if (filter === "source_map") return "Upload source maps with sentry-cli or a supported bundler plugin to make them available here."; if (filter === "proguard_mapping") return "Upload an Android ProGuard or R8 mapping to make it available here."; if (filter === "native_debug_file") return "Upload native debug information with sentry-cli to make it available here."; return "Upload source maps, ProGuard/R8 mappings, or native debug files with an artifact token to make them available here."; }
