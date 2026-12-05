import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";

import type { NotificationMuteRule } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { MuteRuleRows } from "@/features/settings/MuteRuleRows";
import { toMuteRules } from "@/features/settings/muteRuleModel";
import { useAsyncResource } from "@/hooks/useAsyncResource";

export function ProjectMuteRulesCard({ slug }: { slug: string }) {
  const { state, reload } = useAsyncResource<NotificationMuteRule[]>(useCallback(() => api.getNotificationMuteRules(slug), [slug]));
  const [rows, setRows] = useState<NotificationMuteRule[]>([]);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (state.status === "ready") {
      setRows(state.value);
    }
  }, [state]);

  const save = async () => {
    setSaving(true);
    setSaveError(null);
    try {
      setRows(await api.updateNotificationMuteRules(slug, toMuteRules(rows)));
      toast.success("Mute rules saved.");
    } catch (caught) {
      setSaveError(messageFor(caught));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Mute rules</CardTitle>
        <CardDescription>
          Issues whose title, culprit or exception type matches a pattern send nothing to any channel of this project. Patterns
          are RE2 regular expressions searched anywhere in the value; prefix (?i) to ignore case.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {state.status === "loading" && <Skeleton className="h-9 w-full" />}
        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
        {state.status === "ready" && (
          <>
            {saveError !== null && (
              <p role="alert" className="text-destructive text-sm">
                {saveError}
              </p>
            )}
            <MuteRuleRows
              idPrefix="project-mute"
              rows={rows}
              onChange={(next) => {
                setRows(next);
                setSaveError(null);
              }}
            />
            <Button type="button" size="sm" disabled={saving} onClick={() => void save()}>
              {saving ? "Saving…" : "Save mute rules"}
            </Button>
          </>
        )}
      </CardContent>
    </Card>
  );
}
