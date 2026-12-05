import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";

interface CheckboxFieldProps {
  id: string;
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}

export function CheckboxField({ id, label, checked, onChange }: CheckboxFieldProps) {
  return (
    <div className="flex items-center gap-2">
      {/* Radix renders a button, which takes its accessible name from its
          content rather than from an associated <label>. */}
      <Checkbox id={id} aria-labelledby={`${id}-label`} checked={checked} onCheckedChange={(next) => onChange(next === true)} />
      <Label id={`${id}-label`} htmlFor={id} className="font-normal">
        {label}
      </Label>
    </div>
  );
}
