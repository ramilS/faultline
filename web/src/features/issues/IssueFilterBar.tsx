import { useEffect, useState } from "react";
import { ListFilter, Search, X } from "lucide-react";

import type { IssueLevel, IssueStatus, TagKeyFacet } from "@/api";
import { api } from "@/apiClient";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue
} from "@/components/ui/select";
import { FacetSelect } from "@/features/issues/FacetSelect";
import { filterFieldGroups, filterFieldLabel } from "@/features/issues/filterFields";
import { TimeRangePicker } from "@/features/issues/TimeRangePicker";
import type { UrlFilterControls } from "@/features/issues/useUrlFilters";
import { cn } from "@/lib/utils";
import {
  ISSUE_LEVELS,
  ISSUE_SORTS,
  ISSUE_STATUSES,
  nextStatuses,
  parseIssueSort,
  phoneFilterCount,
  rareFilterCount,
  SORT_LABELS,
  tagValuesFor,
  withTagValues,
  type StreamFilters,
  type TagFilter
} from "@/lib/issueFilters";

const STATUS_LABELS: Record<IssueStatus, string> = {
  unresolved: "Unresolved",
  resolved: "Resolved",
  ignored: "Ignored"
};

function statusFilterLabel(statuses: readonly IssueStatus[]): string {
  return statuses.length === 1 ? STATUS_LABELS[statuses[0]] : `${statuses.length} selected`;
}

const LEVEL_LABELS: Record<IssueLevel, string> = {
  fatal: "Fatal",
  error: "Error",
  warning: "Warning",
  info: "Info",
  debug: "Debug"
};

const PHONE_FILTERS_ID = "issue-phone-filters";
const RARE_FILTERS_ID = "issue-rare-filters";

const DEDICATED_TAG_FILTERS: ReadonlyArray<{ key: string; label: string }> = [
  { key: "device", label: "Device" },
  { key: "os", label: "OS" }
];

function hasDedicatedFilter(key: string): boolean {
  return DEDICATED_TAG_FILTERS.some((dedicated) => dedicated.key === key);
}

const ASSIGNED_ANYONE = "anyone";
const ASSIGNED_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: ASSIGNED_ANYONE, label: "Anyone" },
  { value: "me", label: "Assigned to me" },
  { value: "none", label: "Unassigned" }
];

export interface IssueFilterBarProps {
  /**
   * The project whose tag vocabulary feeds the environment, release, and tag
   * pickers. Null across every project: tag values are per-project, so those
   * pickers are left out rather than offering one project's values for all.
   */
  readonly slug: string | null;
  readonly controls: UrlFilterControls;
}

export function IssueFilterBar({ slug, controls }: IssueFilterBarProps) {
  const { filters } = controls;
  const rareCount = rareFilterCount(filters);
  const phoneCount = phoneFilterCount(filters);
  // Below `sm` the toggle also folds status, assignee and sort, so that the
  // filters do not push the results off the screen.
  const [expanded, setExpanded] = useState(rareCount > 0);

  function toggleStatus(status: IssueStatus): void {
    controls.setStatuses(nextStatuses(filters.statuses, status));
  }

  function toggleLevel(level: IssueLevel): void {
    const checked = filters.levels.includes(level);
    controls.setLevels(checked ? filters.levels.filter((candidate) => candidate !== level) : [...filters.levels, level]);
  }

  return (
    <div className="flex flex-col gap-2 border-b px-4 py-3 sm:px-6">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-56 flex-1">
          <Search
            className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2"
            aria-hidden="true"
          />
          <Input
            type="search"
            value={controls.queryDraft}
            onChange={(event) => controls.setQueryDraft(event.target.value)}
            placeholder="Search title or culprit, or filename:cart.js"
            aria-label="Search issues"
            className="h-8 pl-8"
          />
        </div>

        <TimeRangePicker
          value={{ statsPeriod: filters.statsPeriod, start: filters.start, end: filters.end }}
          onChange={controls.setTimeRange}
        />

        <Button
          variant="outline"
          size="sm"
          className="h-8"
          aria-expanded={expanded}
          aria-controls={`${PHONE_FILTERS_ID} ${RARE_FILTERS_ID}`}
          onClick={() => setExpanded((current) => !current)}
        >
          <ListFilter className="size-4" aria-hidden="true" />
          Filters
          {rareCount > 0 && <span className="max-sm:hidden">({rareCount})</span>}
          {phoneCount > 0 && <span className="sm:hidden">({phoneCount})</span>}
        </Button>

        <div id={PHONE_FILTERS_ID} className={cn("contents", !expanded && "max-sm:hidden")}>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="sm" className="h-8">
                Status: {statusFilterLabel(filters.statuses)}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              {ISSUE_STATUSES.map((status) => (
                <DropdownMenuCheckboxItem
                  key={status}
                  checked={filters.statuses.includes(status)}
                  onSelect={(event) => event.preventDefault()}
                  onCheckedChange={() => toggleStatus(status)}
                >
                  {STATUS_LABELS[status]}
                </DropdownMenuCheckboxItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>

          <Select
            value={filters.assigned === "" ? ASSIGNED_ANYONE : filters.assigned}
            onValueChange={(value) => controls.setAssigned(value === ASSIGNED_ANYONE ? "" : value)}
          >
            <SelectTrigger size="sm" aria-label="Filter by assignee" className="h-8">
              <span className="text-muted-foreground">Assignee:</span>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ASSIGNED_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select value={filters.sort} onValueChange={(value) => controls.setSort(parseIssueSort(value))}>
            <SelectTrigger size="sm" aria-label="Sort issues by" className="h-8 sm:ml-auto">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ISSUE_SORTS.map((sort) => (
                <SelectItem key={sort} value={sort}>
                  Sort: {SORT_LABELS[sort]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      <div id={RARE_FILTERS_ID} hidden={!expanded} className="flex flex-wrap items-center gap-2">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" className="h-8">
              {filters.levels.length === 0 ? "Level" : `Level (${filters.levels.length})`}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            {ISSUE_LEVELS.map((level) => (
              <DropdownMenuCheckboxItem
                key={level}
                checked={filters.levels.includes(level)}
                onSelect={(event) => event.preventDefault()}
                onCheckedChange={() => toggleLevel(level)}
              >
                {LEVEL_LABELS[level]}
              </DropdownMenuCheckboxItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>

        <Button
          variant={filters.unseen ? "secondary" : "outline"}
          size="sm"
          className="h-8"
          aria-pressed={filters.unseen}
          onClick={() => controls.setUnseen(!filters.unseen)}
        >
          Only unseen
        </Button>

        {slug !== null && (
          <>
            <FacetFilterIfPopulated
              slug={slug}
              tagKey="environment"
              label="Environment"
              selectedValues={filters.environments}
              onChange={controls.setEnvironments}
            />

            <FacetFilterIfPopulated
              slug={slug}
              tagKey="release"
              label="Release"
              selectedValues={filters.releases}
              onChange={controls.setReleases}
            />

            {DEDICATED_TAG_FILTERS.map(({ key, label }) => (
              <FacetFilterIfPopulated
                key={key}
                slug={slug}
                tagKey={key}
                label={label}
                selectedValues={tagValuesFor(filters.tags, key)}
                onChange={(values) => controls.setTags(withTagValues(filters.tags, key, values))}
              />
            ))}

            <MoreFilters key={slug} slug={slug} tags={filters.tags} onChange={controls.setTags} />
          </>
        )}
      </div>

      {filters.tags.length > 0 && <ActiveTagBadges tags={filters.tags} onChange={controls.setTags} />}
    </div>
  );
}

function tagLabel(tag: TagFilter): string {
  return `${tag.key}:${tag.value}`;
}

function ActiveTagBadges({ tags, onChange }: { tags: StreamFilters["tags"]; onChange: (tags: readonly TagFilter[]) => void }) {
  return (
    <div className="flex flex-wrap gap-1.5" role="group" aria-label="Active tag filters">
      {tags.map((tag) => (
        <Badge key={tagLabel(tag)} variant="secondary" className="gap-1 pr-1 font-mono text-xs">
          {tagLabel(tag)}
          <button
            type="button"
            aria-label={`Remove tag filter ${tagLabel(tag)}`}
            onClick={() => onChange(tags.filter((candidate) => candidate !== tag))}
            className="hover:text-destructive"
          >
            <X className="size-3" aria-hidden="true" />
          </button>
        </Badge>
      ))}
    </div>
  );
}

/**
 * Wraps FacetSelect for a fixed tag key, hiding the control entirely when
 * that key has no values yet: a project that has ingested nothing — or, for
 * release, one whose SDK never sends it — would otherwise get a permanent
 * "No values found" dead end. Issue aggregation writes environment and
 * release as synthetic tag rows (tagDeltasFor in internal/pipeline/
 * aggregate.go), so the control appears once those rows exist.
 */
function FacetFilterIfPopulated({
  slug,
  tagKey,
  label,
  selectedValues,
  onChange
}: {
  slug: string;
  tagKey: string;
  label: string;
  selectedValues: readonly string[];
  onChange: (values: readonly string[]) => void;
}) {
  const [populated, setPopulated] = useState(false);

  useEffect(() => {
    let active = true;
    api
      .listTagValues(slug, tagKey)
      .then((values) => {
        if (active) {
          setPopulated(values.length > 0);
        }
      })
      .catch(() => {
        // A failed vocabulary check just keeps the control hidden; the rest
        // of the filter bar still works.
      });
    return () => {
      active = false;
    };
  }, [slug, tagKey]);

  if (!populated) {
    return null;
  }

  return <FacetSelect slug={slug} tagKey={tagKey} label={label} selectedValues={selectedValues} onChange={onChange} />;
}

/**
 * Filters by any other field the project's events carry: context fields such as
 * the manufacturer or app version, and the project's own tags. A picked field,
 * or one the URL already filters by, gets its own value picker next to the list.
 */
function MoreFilters({
  slug,
  tags,
  onChange
}: {
  slug: string;
  tags: StreamFilters["tags"];
  onChange: (tags: readonly TagFilter[]) => void;
}) {
  const [keys, setKeys] = useState<readonly TagKeyFacet[]>([]);
  const [pickedKeys, setPickedKeys] = useState<readonly string[]>([]);

  useEffect(() => {
    let active = true;
    api
      .listTagKeys(slug)
      .then((result) => {
        // The server already excludes environment/release from this list —
        // see TagKeys in internal/storage/postgres/issues.go — so this
        // control only ever offers keys without a dedicated filter.
        if (active) {
          setKeys(result.filter(({ key }) => !hasDedicatedFilter(key)));
        }
      })
      .catch(() => {
        // A failed vocabulary fetch just leaves the picker empty; the rest
        // of the filter bar still works.
      });
    return () => {
      active = false;
    };
  }, [slug]);

  const filteredKeys = tags.map((tag) => tag.key).filter((key) => !hasDedicatedFilter(key));
  const shownKeys = [...new Set([...pickedKeys, ...filteredKeys])];
  const groups = filterFieldGroups(keys.filter(({ key }) => !shownKeys.includes(key)));

  return (
    <>
      {shownKeys.map((key) => (
        <FacetSelect
          key={key}
          slug={slug}
          tagKey={key}
          label={filterFieldLabel(key)}
          selectedValues={tagValuesFor(tags, key)}
          onChange={(values) => {
            // Clearing the last value drops the key from the URL; its open picker must stay.
            setPickedKeys(shownKeys);
            onChange(withTagValues(tags, key, values));
          }}
        />
      ))}

      {groups.length > 0 && (
        <Select value="" onValueChange={(key) => setPickedKeys([...shownKeys, key])}>
          <SelectTrigger size="sm" aria-label="Add a filter" className="h-8">
            <SelectValue placeholder="More filters" />
          </SelectTrigger>
          <SelectContent>
            {groups.map((group) => (
              <SelectGroup key={group.label}>
                <SelectLabel>{group.label}</SelectLabel>
                {group.fields.map((field) => (
                  <SelectItem key={field.key} value={field.key}>
                    {field.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            ))}
          </SelectContent>
        </Select>
      )}
    </>
  );
}
