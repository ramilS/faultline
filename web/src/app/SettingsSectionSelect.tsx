import { useLocation, useNavigate } from "react-router-dom";

import type { NavGroup } from "@/app/navItems";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";

export function SettingsSectionSelect({ groups }: { readonly groups: readonly NavGroup[] }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  return (
    <Select value={pathname} onValueChange={(to) => void navigate(to)}>
      <SelectTrigger aria-label="Settings section" className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {groups.map((group) => (
          <SelectGroup key={group.label}>
            {group.label !== null && <SelectLabel>{group.label}</SelectLabel>}
            {group.items.map((item) => (
              <SelectItem key={item.to} value={item.to}>
                {item.label}
              </SelectItem>
            ))}
          </SelectGroup>
        ))}
      </SelectContent>
    </Select>
  );
}
