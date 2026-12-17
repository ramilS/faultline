import type { BrandCategory } from "../../components/brandMatching.ts";
import type { EventContext } from "./payloadReaders.ts";

interface ContextIcon {
  readonly category: BrandCategory;
  readonly fieldLabel: string;
}

const IDENTIFYING_FIELDS: ReadonlyMap<string, { category: BrandCategory; labels: readonly string[] }> = new Map([
  ["os", { category: "os", labels: ["name"] }],
  ["browser", { category: "browser", labels: ["name"] }],
  ["runtime", { category: "runtime", labels: ["name"] }],
  ["device", { category: "device", labels: ["manufacturer", "model", "family"] }]
]);

export function contextIcon(context: EventContext): ContextIcon | null {
  const identifying = IDENTIFYING_FIELDS.get(context.name.toLowerCase());
  const fieldLabel = identifying?.labels.find((label) => context.fields.some((field) => field.label === label));
  return identifying === undefined || fieldLabel === undefined ? null : { category: identifying.category, fieldLabel };
}
