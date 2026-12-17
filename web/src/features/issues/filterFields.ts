import type { TagKeyFacet } from "@/api";
import type { BrandCategory } from "@/components/brandMatching";

interface FilterField {
  readonly key: string;
  readonly label: string;
  readonly iconCategory?: BrandCategory;
}

export interface FilterFieldGroup {
  readonly label: string;
  readonly fields: readonly FilterField[];
}

/** The keys ingest derives from event contexts: filterableContexts.tags in internal/ingest/sentry_context_tags.go. */
const CONTEXT_FIELD_GROUPS: readonly FilterFieldGroup[] = [
  {
    label: "Device",
    fields: [
      { key: "device", label: "Device", iconCategory: "device" },
      { key: "device.family", label: "Device family", iconCategory: "device" },
      { key: "device.manufacturer", label: "Manufacturer", iconCategory: "device" },
      { key: "device.arch", label: "Architecture" },
      { key: "device.simulator", label: "Simulator" },
      { key: "device.orientation", label: "Orientation" },
      { key: "device.connection_type", label: "Connection type" },
      { key: "device.online", label: "Online" },
      { key: "device.low_memory", label: "Low memory" },
      { key: "locale", label: "Locale" }
    ]
  },
  {
    label: "OS",
    fields: [
      { key: "os", label: "OS", iconCategory: "os" },
      { key: "os.name", label: "OS name", iconCategory: "os" },
      { key: "os.rooted", label: "Rooted" }
    ]
  },
  {
    label: "App",
    fields: [
      { key: "app.version", label: "App version" },
      { key: "app.build", label: "App build" },
      { key: "app.identifier", label: "App identifier" },
      { key: "app.build_type", label: "Build type" },
      { key: "app.in_foreground", label: "In foreground" }
    ]
  },
  {
    label: "Runtime and browser",
    fields: [
      { key: "runtime", label: "Runtime", iconCategory: "runtime" },
      { key: "runtime.name", label: "Runtime name", iconCategory: "runtime" },
      { key: "browser", label: "Browser", iconCategory: "browser" },
      { key: "browser.name", label: "Browser name", iconCategory: "browser" }
    ]
  }
];

const CONTEXT_FIELDS = new Map(CONTEXT_FIELD_GROUPS.flatMap((group) => group.fields).map((field) => [field.key, field]));

export function filterFieldLabel(key: string): string {
  return CONTEXT_FIELDS.get(key)?.label ?? key;
}

export function filterFieldIconCategory(key: string): BrandCategory | null {
  return CONTEXT_FIELDS.get(key)?.iconCategory ?? null;
}

export function ownTagsFirst<T extends { readonly key: string }>(facets: readonly T[]): readonly T[] {
  return [
    ...facets.filter((facet) => !CONTEXT_FIELDS.has(facet.key)),
    ...facets.filter((facet) => CONTEXT_FIELDS.has(facet.key))
  ];
}

export function filterFieldGroups(keys: readonly TagKeyFacet[]): readonly FilterFieldGroup[] {
  const present = new Set(keys.map((facet) => facet.key));
  const contextGroups = CONTEXT_FIELD_GROUPS.map((group) => ({
    label: group.label,
    fields: group.fields.filter((field) => present.has(field.key))
  }));
  const ownTags = keys.filter((facet) => !CONTEXT_FIELDS.has(facet.key)).map(({ key }) => ({ key, label: key }));
  return [...contextGroups, { label: "Tags", fields: ownTags }].filter((group) => group.fields.length > 0);
}
