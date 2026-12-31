import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { TimeRangeValue } from "@/features/issues/TimeRangePicker";
import { TimeRangePicker } from "@/features/issues/TimeRangePicker";

/** Radix Select refuses an empty value, which is how "every environment" is stored. */
const ENVIRONMENT_PREFIX = "environment:";

export interface EventFilterBarProps {
  readonly environments: readonly string[];
  readonly environment: string;
  readonly onEnvironmentChange: (value: string) => void;
  readonly timeRange: TimeRangeValue;
  readonly onTimeRangeChange: (value: TimeRangeValue) => void;
}

/**
 * Scopes the events pager below to one environment and/or time range. Not
 * `IssueFilterBar`: that component's status/level/assigned/tag/sort controls
 * describe a set of issues, not one issue's own events.
 */
export function EventFilterBar({ environments, environment, onEnvironmentChange, timeRange, onTimeRangeChange }: EventFilterBarProps) {
  if (environments.length < 2) {
    // A single-environment project has nothing to filter by; the time range
    // control alone still earns its place.
    return (
      <div className="flex items-center gap-2">
        <TimeRangePicker subject="Events" value={timeRange} onChange={onTimeRangeChange} />
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select value={`${ENVIRONMENT_PREFIX}${environment}`} onValueChange={(value) => onEnvironmentChange(value.slice(ENVIRONMENT_PREFIX.length))}>
        <SelectTrigger size="sm" aria-label="Environment">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ENVIRONMENT_PREFIX}>All environments</SelectItem>
          {environments.map((env) => (
            <SelectItem key={env} value={`${ENVIRONMENT_PREFIX}${env}`}>
              {env}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <TimeRangePicker subject="Events" value={timeRange} onChange={onTimeRangeChange} />
    </div>
  );
}
