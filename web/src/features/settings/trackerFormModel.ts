import type { TrackerIntegration, TrackerIntegrationInput, TrackerKind, TrackerSettings } from "../../api.ts";
import { DEFAULT_TRACKER_ICON, isHexColor } from "../../components/trackerIcons.ts";
import { parseCommaList } from "./commaList.ts";
import { headerRowsError, toHeaderInputs, type HeaderRow } from "./headerRowsModel.ts";
import { TRACKER_KINDS, type TrackerTextField } from "./trackerKinds.ts";

export type TrackerMethod = "POST" | "PUT";

export interface TrackerFormValues extends Record<TrackerTextField, string> {
  name: string;
  kind: TrackerKind;
  target: string;
  /** Blank on edit means "keep the stored token" unless removeSecret is set. */
  secret: string;
  removeSecret: boolean;
  enabled: boolean;
  labels: string;
  method: TrackerMethod;
  idPointer: string;
  urlPointer: string;
  urlTemplate: string;
  iconName: string;
  iconColor: string;
  bodyTemplate: string;
  headers: HeaderRow[];
  allProjects: boolean;
  projects: string[];
}

export interface TrackerFormErrors extends Record<TrackerTextField, string | null> {
  name: string | null;
  target: string | null;
  secret: string | null;
  labels: string | null;
  pointers: string | null;
  urlTemplate: string | null;
  iconColor: string | null;
  headers: string | null;
  projects: string | null;
}

export const NO_TRACKER_FORM_ERRORS: TrackerFormErrors = {
  name: null,
  target: null,
  secret: null,
  team: null,
  repository: null,
  project: null,
  email: null,
  issueType: null,
  labels: null,
  pointers: null,
  urlTemplate: null,
  iconColor: null,
  headers: null,
  projects: null
};

export function initialTrackerFormValues(integration: TrackerIntegration | null): TrackerFormValues {
  const settings = integration?.settings ?? {};
  return {
    name: integration?.name ?? "",
    kind: integration?.kind ?? "linear",
    target: integration?.target ?? "",
    secret: "",
    removeSecret: false,
    enabled: integration?.enabled ?? true,
    team: settings.team ?? "",
    repository: settings.repository ?? "",
    project: settings.project ?? "",
    email: settings.email ?? "",
    issueType: settings.issue_type ?? "Task",
    labels: (settings.labels ?? []).join(", "),
    method: settings.method === "PUT" ? "PUT" : "POST",
    idPointer: settings.id_pointer ?? "/id",
    urlPointer: settings.url_pointer ?? "/url",
    urlTemplate: settings.url_template ?? "",
    iconName: settings.icon?.name ?? DEFAULT_TRACKER_ICON,
    iconColor: settings.icon?.color ?? "",
    bodyTemplate: integration?.body_template ?? "",
    headers: (integration?.header_names ?? []).map((name) => ({ name, value: "", stored: true })),
    allProjects: integration?.all_projects ?? true,
    projects: integration?.projects ?? []
  };
}

export function withTrackerKind(values: TrackerFormValues, kind: TrackerKind): TrackerFormValues {
  const { name, enabled, allProjects, projects } = values;
  return { ...initialTrackerFormValues(null), kind, name, enabled, allProjects, projects };
}

const HTTP_URL = /^https?:\/\/[^/\s]+/i;
const TASK_ID_ACTION = /^[^{}]*\{\{ *\.ID *\}\}[^{}]*$/;

function effectiveTarget(kind: TrackerKind, target: string): string {
  return target.trim().replace(/\/+$/, "") || (TRACKER_KINDS[kind].target?.fallback ?? "");
}

function targetChanged(values: TrackerFormValues, stored: TrackerIntegration): boolean {
  return TRACKER_KINDS[values.kind].target !== null && effectiveTarget(values.kind, values.target) !== stored.target;
}

export function trackerFormErrors(values: TrackerFormValues, stored: TrackerIntegration | null, instance: boolean): TrackerFormErrors {
  const spec = TRACKER_KINDS[values.kind];
  const errors: TrackerFormErrors = { ...NO_TRACKER_FORM_ERRORS };
  if (values.name.trim() === "") {
    errors.name = "Give the tracker a name.";
  }
  if (spec.target !== null && !HTTP_URL.test(effectiveTarget(values.kind, values.target))) {
    errors.target = "Enter an http:// or https:// URL.";
  }
  errors.secret = secretError(values, stored);
  for (const field of spec.fields) {
    errors[field.key] = field.accepts.test(values[field.key].trim()) ? null : field.error;
  }
  const labelRule = spec.labels?.rule;
  if (labelRule !== undefined && !parseCommaList(values.labels).every((label) => labelRule.accepts.test(label))) {
    errors.labels = labelRule.error;
  }
  if (values.kind === "http") {
    errors.pointers = [values.idPointer, values.urlPointer].every((pointer) => /^(\/.*)?$/.test(pointer.trim()))
      ? null
      : "Start each path with a slash, such as /data/id.";
    errors.urlTemplate = urlTemplateError(values.urlTemplate.trim());
    errors.iconColor = values.iconColor.trim() === "" || isHexColor(values.iconColor.trim()) ? null : "Enter a color such as #7c3aed.";
    errors.headers = headersError(values, stored);
  }
  if (instance && !values.allProjects && values.projects.length === 0) {
    errors.projects = "Choose at least one project, or all of them.";
  }
  return errors;
}

function secretError(values: TrackerFormValues, stored: TrackerIntegration | null): string | null {
  if (values.secret.trim() !== "" || values.removeSecret) {
    return null;
  }
  if (stored === null) {
    return TRACKER_KINDS[values.kind].secret.missing;
  }
  return stored.has_secret && targetChanged(values, stored) ? "Enter the token again: the saved one stays with the old URL." : null;
}

function urlTemplateError(template: string): string | null {
  if (template === "" || (HTTP_URL.test(template) && TASK_ID_ACTION.test(template))) {
    return null;
  }
  return "Enter an http:// or https:// URL with {{.ID}} in it once.";
}

function headersError(values: TrackerFormValues, stored: TrackerIntegration | null): string | null {
  const kept = values.headers.find((row) => row.stored && row.value.trim() === "");
  if (kept !== undefined && stored !== null && targetChanged(values, stored)) {
    return `Enter the value of ${kept.name} again: saved values stay with the old URL.`;
  }
  return headerRowsError(values.headers);
}

export function hasTrackerFormError(errors: TrackerFormErrors): boolean {
  return Object.values(errors).some((error) => error !== null);
}

export function toTrackerInput(values: TrackerFormValues, isEditing: boolean, instance: boolean): TrackerIntegrationInput {
  const spec = TRACKER_KINDS[values.kind];
  const secret = values.secret.trim();
  const custom = values.kind === "http";
  return {
    name: values.name.trim(),
    kind: values.kind,
    target: spec.target === null ? "" : values.target.trim(),
    enabled: values.enabled,
    settings: custom ? customSettings(values) : presetSettings(values),
    ...(secret !== "" || values.removeSecret || !isEditing ? { secret } : {}),
    ...(custom ? { body_template: values.bodyTemplate.trim(), headers: toHeaderInputs(values.headers) } : {}),
    ...(instance ? { all_projects: values.allProjects, projects: values.allProjects ? [] : values.projects } : {})
  };
}

function presetSettings(values: TrackerFormValues): TrackerSettings {
  const spec = TRACKER_KINDS[values.kind];
  const text = Object.fromEntries(spec.fields.map((field) => [field.setting, values[field.key].trim()]));
  return spec.labels === null ? text : { ...text, labels: parseCommaList(values.labels) };
}

function customSettings(values: TrackerFormValues): TrackerSettings {
  const color = values.iconColor.trim();
  return {
    method: values.method,
    id_pointer: values.idPointer.trim(),
    url_pointer: values.urlPointer.trim(),
    url_template: values.urlTemplate.trim(),
    icon: color === "" ? { name: values.iconName } : { name: values.iconName, color }
  };
}

export function describeDestination({ kind, target, settings }: TrackerIntegration): string {
  switch (kind) {
    case "linear":
      return `Team ${settings.team ?? ""}`;
    case "github":
      return `${settings.repository ?? ""} at ${target}`;
    case "http":
      return `${settings.method ?? "POST"} ${target}`;
    default:
      return `${settings.project ?? ""} at ${target}`;
  }
}

export function formatPreviewBody(body: string): string {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
}
