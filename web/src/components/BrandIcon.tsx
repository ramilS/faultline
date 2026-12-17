import { Code, Cpu, Globe, MessageSquare, Monitor, Smartphone, Ticket, Webhook, type LucideIcon } from "lucide-react";

import { brandIconFor, type BrandCategory } from "@/components/brandMatching";
import { cn } from "@/lib/utils";

const CATEGORY_ICONS: Record<BrandCategory, LucideIcon> = {
  os: Monitor,
  browser: Globe,
  device: Smartphone,
  runtime: Cpu,
  platform: Code,
  tracker: Ticket,
  channel: MessageSquare
};

interface BrandIconProps {
  category: BrandCategory;
  value: string;
  className?: string;
}

export function BrandIcon({ category, value, className }: BrandIconProps) {
  const brand = brandIconFor(category, value);
  const classes = cn("size-4 shrink-0", className);

  if (brand === null) {
    const Fallback = category === "channel" && value === "webhook" ? Webhook : CATEGORY_ICONS[category];
    return <Fallback className={classes} aria-hidden="true" />;
  }
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" className={classes} aria-hidden="true">
      <path d={brand.path} />
    </svg>
  );
}
