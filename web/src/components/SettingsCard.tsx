import type { ReactNode } from "react";

import { Card, CardContent, CardDescription, CardTitle } from "@/components/ui/card";

interface SettingsCardProps {
  id: string;
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}

export function SettingsCard({ id, title, description, action, children }: SettingsCardProps) {
  const headingId = `${id}-heading`;
  return (
    <Card id={id} aria-labelledby={headingId} role="region" className="scroll-mt-24 gap-4 py-5">
      <div data-slot="card-header" className="flex flex-col gap-3 px-5 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0 space-y-1.5">
          <CardTitle id={headingId} role="heading" aria-level={2} className="text-sm">
            {title}
          </CardTitle>
          {description !== undefined && <CardDescription>{description}</CardDescription>}
        </div>
        {action !== undefined && <div className="shrink-0">{action}</div>}
      </div>
      <CardContent className="px-5">{children}</CardContent>
    </Card>
  );
}

interface SettingRowProps {
  title: string;
  status?: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
}

export function SettingRow({ title, status, description, actions }: SettingRowProps) {
  return (
    <div className="flex flex-col gap-3 py-4 first:pt-0 last:pb-0 sm:flex-row sm:items-start sm:justify-between">
      <div className="min-w-0 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          {title}
          {status}
        </p>
        {description !== undefined && <div className="text-muted-foreground text-sm">{description}</div>}
      </div>
      {actions !== undefined && <div className="flex shrink-0 flex-wrap gap-2">{actions}</div>}
    </div>
  );
}
