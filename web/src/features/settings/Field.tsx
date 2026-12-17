import type { ReactNode } from "react";

import { Label } from "@/components/ui/label";

export function describedBy(id: string, error: string | null, hasHint: boolean): string | undefined {
  const ids = [error === null ? null : `${id}-error`, hasHint ? `${id}-hint` : null].filter((value) => value !== null);
  return ids.length === 0 ? undefined : ids.join(" ");
}

interface FieldProps {
  id: string;
  label: string;
  error: string | null;
  hint?: string;
  children: ReactNode;
}

export function Field({ id, label, error, hint, children }: FieldProps) {
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint !== undefined && (
        <p id={`${id}-hint`} className="text-muted-foreground text-xs">
          {hint}
        </p>
      )}
      {error !== null && (
        <p id={`${id}-error`} role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </div>
  );
}
