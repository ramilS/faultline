import type { NotificationMuteField, NotificationMuteRule } from "@/api";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { MAX_MUTE_RULES, MUTE_FIELD_ORDER, MUTE_FIELDS, NEW_MUTE_RULE } from "@/features/settings/muteRuleModel";

interface MuteRuleRowsProps {
  idPrefix: string;
  rows: NotificationMuteRule[];
  onChange: (rows: NotificationMuteRule[]) => void;
}

export function MuteRuleRows({ idPrefix, rows, onChange }: MuteRuleRowsProps) {
  const change = (index: number, changes: Partial<NotificationMuteRule>) =>
    onChange(rows.map((row, at) => (at === index ? { ...row, ...changes } : row)));
  return (
    <div className="space-y-2">
      {rows.map((row, index) => (
        <div key={index} className="flex gap-2">
          <Select value={row.field} onValueChange={(value) => change(index, { field: value as NotificationMuteField })}>
            <SelectTrigger id={`${idPrefix}-field-${index}`} aria-label={`Mute rule ${index + 1} field`} className="w-40 shrink-0">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {MUTE_FIELD_ORDER.map((field) => (
                <SelectItem key={field} value={field}>
                  {MUTE_FIELDS[field]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input
            aria-label={`Mute rule ${index + 1} pattern`}
            value={row.pattern}
            onChange={(event) => change(index, { pattern: event.target.value })}
            placeholder="^ChunkLoadError$"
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
        disabled={rows.length >= MAX_MUTE_RULES}
        onClick={() => onChange([...rows, NEW_MUTE_RULE])}
      >
        Add mute rule
      </Button>
    </div>
  );
}
