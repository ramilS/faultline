import { TrackerIcon } from "@/components/TrackerIcon";
import { TRACKER_ICONS } from "@/components/trackerIcons";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { describedBy, Field } from "@/features/settings/Field";
import { HeaderRows } from "@/features/settings/HeaderRows";
import type { TrackerFormErrors, TrackerFormValues, TrackerMethod } from "@/features/settings/trackerFormModel";
import { TASK_TEMPLATE_VARIABLES } from "@/features/settings/trackerKinds";

interface CustomTrackerFieldsProps {
  values: TrackerFormValues;
  errors: TrackerFormErrors;
  onChange: (changes: Partial<TrackerFormValues>) => void;
}

export function CustomTrackerFields({ values, errors, onChange }: CustomTrackerFieldsProps) {
  return (
    <>
      <HeaderRows rows={values.headers} error={errors.headers} onChange={(headers) => onChange({ headers })} />

      <div className="space-y-2">
        <Label htmlFor="tracker-method">Method</Label>
        <Select value={values.method} onValueChange={(value) => onChange({ method: value as TrackerMethod })}>
          <SelectTrigger id="tracker-method" className="w-full sm:w-32">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="POST">POST</SelectItem>
            <SelectItem value="PUT">PUT</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <Field
        id="tracker-body-template"
        label="Body template (optional)"
        error={null}
        hint={`Go text/template. Blank sends Faultline's JSON payload. Variables: ${TASK_TEMPLATE_VARIABLES}. {{json .Title}} writes a quoted JSON string.`}
      >
        <textarea
          id="tracker-body-template"
          value={values.bodyTemplate}
          onChange={(event) => onChange({ bodyTemplate: event.target.value })}
          rows={5}
          spellCheck={false}
          placeholder={'{"summary": {{json .Title}}, "description": {{json .Body}}}'}
          className="border-input bg-background placeholder:text-muted-foreground focus-visible:ring-ring/50 w-full rounded-md border px-3 py-2 font-mono text-sm shadow-xs outline-none focus-visible:ring-[3px]"
          aria-describedby="tracker-body-template-hint"
        />
      </Field>

      <AnswerFields values={values} errors={errors} onChange={onChange} />
      <IconFields values={values} errors={errors} onChange={onChange} />
    </>
  );
}

function AnswerFields({ values, errors, onChange }: CustomTrackerFieldsProps) {
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Reading the answer</legend>
      <p id="tracker-pointers-hint" className="text-muted-foreground text-xs">
        JSON Pointers to the created task&apos;s id and URL in the tracker&apos;s JSON answer, such as /data/id.
      </p>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="tracker-id-pointer" label="Path to the id" error={null}>
          <Input
            id="tracker-id-pointer"
            value={values.idPointer}
            onChange={(event) => onChange({ idPointer: event.target.value })}
            placeholder="/id"
            className="font-mono"
            spellCheck={false}
            aria-invalid={errors.pointers !== null}
            aria-describedby={describedBy("tracker-pointers", errors.pointers, true)}
          />
        </Field>
        <Field id="tracker-url-pointer" label="Path to the URL" error={null}>
          <Input
            id="tracker-url-pointer"
            value={values.urlPointer}
            onChange={(event) => onChange({ urlPointer: event.target.value })}
            placeholder="/url"
            className="font-mono"
            spellCheck={false}
            aria-invalid={errors.pointers !== null}
            aria-describedby={describedBy("tracker-pointers", errors.pointers, true)}
          />
        </Field>
      </div>
      {errors.pointers !== null && (
        <p id="tracker-pointers-error" role="alert" className="text-destructive text-xs">
          {errors.pointers}
        </p>
      )}
      <Field
        id="tracker-url-template"
        label="Task URL (optional)"
        error={errors.urlTemplate}
        hint="Builds the link from the id, for a tracker whose answer has no page URL. Used instead of the path above."
      >
        <Input
          id="tracker-url-template"
          value={values.urlTemplate}
          onChange={(event) => onChange({ urlTemplate: event.target.value })}
          placeholder="https://tracker.example.com/issue/{{.ID}}"
          className="font-mono"
          autoComplete="off"
          spellCheck={false}
          aria-invalid={errors.urlTemplate !== null}
          aria-describedby={describedBy("tracker-url-template", errors.urlTemplate, true)}
        />
      </Field>
    </fieldset>
  );
}

function IconFields({ values, errors, onChange }: CustomTrackerFieldsProps) {
  const color = values.iconColor.trim();
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <div className="space-y-2">
        <Label htmlFor="tracker-icon">Icon</Label>
        <Select value={values.iconName} onValueChange={(iconName) => onChange({ iconName })}>
          <SelectTrigger id="tracker-icon" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {!TRACKER_ICONS.has(values.iconName) && (
              <SelectItem value={values.iconName}>
                <TrackerIcon kind="http" icon={{ color }} />
                {values.iconName} (shown as a ticket)
              </SelectItem>
            )}
            {[...TRACKER_ICONS].map(([name, { label }]) => (
              <SelectItem key={name} value={name}>
                <TrackerIcon kind="http" icon={{ name, color }} />
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Field
        id="tracker-icon-color"
        label="Icon color (optional)"
        error={errors.iconColor}
        hint="As #rrggbb. Lightened or darkened where needed to stay visible in both themes."
      >
        <Input
          id="tracker-icon-color"
          value={values.iconColor}
          onChange={(event) => onChange({ iconColor: event.target.value })}
          placeholder="#7c3aed"
          className="font-mono"
          spellCheck={false}
          aria-invalid={errors.iconColor !== null}
          aria-describedby={describedBy("tracker-icon-color", errors.iconColor, true)}
        />
      </Field>
    </div>
  );
}
