import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { HeaderRow } from "@/features/settings/headerRowsModel";

interface HeaderRowsProps {
  rows: HeaderRow[];
  error: string | null;
  onChange: (rows: HeaderRow[]) => void;
}

export function HeaderRows({ rows, error, onChange }: HeaderRowsProps) {
  const change = (index: number, changes: Partial<HeaderRow>) =>
    onChange(rows.map((row, at) => (at === index ? { ...row, ...changes } : row)));
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Headers (optional)</legend>
      <p className="text-muted-foreground text-xs">
        Sent with every request, for example Authorization. Values are stored like the secret and never shown again; leave a
        saved one blank to keep it.
      </p>
      {rows.map((row, index) => (
        <div key={index} className="flex gap-2">
          <Input
            aria-label={`Header ${index + 1} name`}
            value={row.name}
            onChange={(event) => change(index, { name: event.target.value, stored: false })}
            placeholder="Authorization"
            className="font-mono"
            spellCheck={false}
          />
          <Input
            aria-label={`Header ${index + 1} value`}
            type="password"
            autoComplete="off"
            value={row.value}
            onChange={(event) => change(index, { value: event.target.value })}
            placeholder={row.stored ? "••••••••" : "Bearer …"}
            className="font-mono"
          />
          <Button type="button" variant="outline" onClick={() => onChange(rows.filter((_, at) => at !== index))}>
            Remove
          </Button>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" onClick={() => onChange([...rows, { name: "", value: "", stored: false }])}>
        Add header
      </Button>
      {error !== null && (
        <p role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </fieldset>
  );
}
