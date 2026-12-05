import type { NotificationTagFilter } from "@/api";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

const MAX_TAG_FILTERS = 10;

interface TagFilterRowsProps {
  rows: NotificationTagFilter[];
  error: string | null;
  onChange: (rows: NotificationTagFilter[]) => void;
}

export function TagFilterRows({ rows, error, onChange }: TagFilterRowsProps) {
  const change = (index: number, changes: Partial<NotificationTagFilter>) =>
    onChange(rows.map((row, at) => (at === index ? { ...row, ...changes } : row)));
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Tags (optional)</legend>
      <p className="text-muted-foreground text-xs">
        Notify only when the event that triggered the notification has every tag listed. * in a value stands for any text, as
        in acme-*.
      </p>
      {rows.map((row, index) => (
        <div key={index} className="flex gap-2">
          <Input
            aria-label={`Tag filter ${index + 1} key`}
            value={row.key}
            onChange={(event) => change(index, { key: event.target.value })}
            placeholder="customer"
            className="font-mono"
            spellCheck={false}
          />
          <Input
            aria-label={`Tag filter ${index + 1} value`}
            value={row.value}
            onChange={(event) => change(index, { value: event.target.value })}
            placeholder="acme-*"
            className="font-mono"
            spellCheck={false}
          />
          <Button type="button" variant="outline" onClick={() => onChange(rows.filter((_, at) => at !== index))}>
            Remove
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={rows.length >= MAX_TAG_FILTERS}
        onClick={() => onChange([...rows, { key: "", value: "" }])}
      >
        Add tag filter
      </Button>
      {error !== null && (
        <p role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </fieldset>
  );
}
