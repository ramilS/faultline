import type { CSSProperties } from "react";

import type { TrackerIconSetting, TrackerKind } from "@/api";
import { BrandIcon } from "@/components/BrandIcon";
import { isHexColor, TRACKER_ICONS } from "@/components/trackerIcons";
import { cn } from "@/lib/utils";

// Lightness bounds that give any hue at least 3:1 contrast on the theme's surfaces.
const LEGIBLE_COLOR =
  "text-[oklch(from_var(--tracker-color)_min(l,0.58)_c_h)] dark:text-[oklch(from_var(--tracker-color)_max(l,0.7)_c_h)]";

interface TrackerIconProps {
  kind: TrackerKind | "";
  icon?: TrackerIconSetting;
  className?: string;
}

export function TrackerIcon({ kind, icon = {}, className }: TrackerIconProps) {
  const custom = kind === "http" ? TRACKER_ICONS.get(icon.name ?? "") : undefined;
  const color = kind === "http" && icon.color !== undefined && isHexColor(icon.color) ? icon.color : null;
  const style = color === null ? undefined : ({ "--tracker-color": color } as CSSProperties);
  return (
    <span className={cn("inline-flex shrink-0", color !== null && LEGIBLE_COLOR, className)} style={style} aria-hidden="true">
      {custom === undefined ? <BrandIcon category="tracker" value={kind} className="text-current" /> : <custom.icon className="size-4 text-current" />}
    </span>
  );
}
