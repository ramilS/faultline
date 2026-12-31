import { FileKey } from "lucide-react";
import { useCallback, useState } from "react";

import type { ArtifactToken, CreatedArtifactToken } from "@/api";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { SettingsCard } from "@/components/SettingsCard";
import { Skeleton } from "@/components/ui/skeleton";
import { useSession } from "@/features/auth/SessionProvider";
import { ArtifactTokenList } from "@/features/settings/ArtifactTokenList";
import { CreateArtifactTokenDialog } from "@/features/settings/CreateArtifactTokenDialog";
import { RevealedArtifactToken } from "@/features/settings/RevealedArtifactToken";
import { RevokeArtifactTokenDialog } from "@/features/settings/RevokeArtifactTokenDialog";
import { useAsyncResource } from "@/hooks/useAsyncResource";

export function ArtifactTokensCard({ slug }: { slug: string }) {
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const { state, reload } = useAsyncResource<ArtifactToken[]>(useCallback(() => api.listArtifactTokens(slug), [slug]));
  const [revealed, setRevealed] = useState<CreatedArtifactToken | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ArtifactToken | null>(null);

  const revealCreated = async (created: CreatedArtifactToken) => {
    setRevealed(created);
    await reload({ silent: true });
  };

  const forgetRevokedToken = async (revokedTokenId: number) => {
    setRevealed((current) => (current !== null && current.token.id === revokedTokenId ? null : current));
    await reload({ silent: true });
  };

  return (
    <SettingsCard
      id="artifact-tokens"
      title="Artifact tokens"
      description={
        isOwner
          ? "sentry-cli and the Gradle plugin upload debug files with one of these."
          : "sentry-cli and the Gradle plugin upload debug files with one of these. Artifact tokens are managed by an owner."
      }
      action={
        isOwner && state.status === "ready" && state.value.length > 0 ? (
          <CreateArtifactTokenDialog slug={slug} onCreated={revealCreated} />
        ) : undefined
      }
    >
      <div className="space-y-4">
        {revealed !== null && <RevealedArtifactToken rawToken={revealed.raw_token} onDismiss={() => setRevealed(null)} />}

        {state.status === "loading" && (
          <div className="space-y-2">
            {[0, 1, 2].map((row) => (
              <Skeleton key={row} className="h-12 w-full" />
            ))}
          </div>
        )}

        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}

        {state.status === "ready" && state.value.length === 0 && (
          <EmptyState
            icon={FileKey}
            title="No artifact tokens yet"
            description={
              isOwner
                ? "Uploads of source maps and ProGuard mappings need a token. Create one, then set it as SENTRY_AUTH_TOKEN in the build that uploads them."
                : "Uploads of source maps and ProGuard mappings need a token."
            }
            action={isOwner ? <CreateArtifactTokenDialog slug={slug} onCreated={revealCreated} /> : undefined}
          />
        )}

        {state.status === "ready" && state.value.length > 0 && (
          <ArtifactTokenList tokens={state.value} onRevokeRequested={setRevokeTarget} />
        )}
      </div>

      <RevokeArtifactTokenDialog
        slug={slug}
        target={revokeTarget}
        onClose={() => setRevokeTarget(null)}
        onRevoked={forgetRevokedToken}
      />
    </SettingsCard>
  );
}
