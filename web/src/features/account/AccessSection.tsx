import { useCallback } from "react";

import type { UserRole } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { SettingRow } from "@/components/SettingsCard";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { useAsyncResource } from "@/hooks/useAsyncResource";

export function AccessSection({ role }: { role: UserRole }) {
  if (role === "owner") {
    return <SettingRow title="Owner" description="You see every project and manage projects, users and settings." />;
  }
  return (
    <div className="divide-border divide-y">
      <SettingRow title="Member" description="You read and triage issues. Settings and users are managed by the owner." />
      <OwnGroups />
    </div>
  );
}

function OwnGroups() {
  const { state, reload } = useAsyncResource<string[]>(useCallback(() => api.listOwnGroups(), []));

  if (state.status === "loading") {
    return <Skeleton className="mt-4 h-10 w-full" />;
  }
  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }
  if (state.value.length === 0) {
    return <SettingRow title="Groups" description="You are not in any group, so you see no projects. Ask the owner to add you to one." />;
  }
  return (
    <SettingRow
      title="Groups"
      description={
        <div className="space-y-2">
          <p>You see the projects of these groups.</p>
          <ul className="flex flex-wrap gap-2" aria-label="Your groups">
            {state.value.map((name) => (
              <li key={name}>
                <Badge variant="outline">{name}</Badge>
              </li>
            ))}
          </ul>
        </div>
      }
    />
  );
}
