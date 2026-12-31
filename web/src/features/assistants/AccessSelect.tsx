import type { AccessLevel } from "@/api";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

import { ACCESS_LABELS } from "./accessLevel";

interface AccessSelectProps {
  id: string;
  value: AccessLevel;
  levels: readonly AccessLevel[];
  describedBy: string;
  onChange: (access: AccessLevel) => void;
}

export function AccessSelect({ id, value, levels, describedBy, onChange }: AccessSelectProps) {
  const choose = (chosen: string) => {
    const level = levels.find((candidate) => candidate === chosen);
    if (level !== undefined) {
      onChange(level);
    }
  };
  return (
    <Select value={value} onValueChange={choose}>
      <SelectTrigger id={id} className="w-full" aria-describedby={describedBy}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {levels.map((level) => (
          <SelectItem key={level} value={level}>
            {ACCESS_LABELS[level]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
