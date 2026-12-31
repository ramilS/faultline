import type { EventDetail } from "../../api.ts";
import type { CspViolation, EventPayloadFields, HttpRequest } from "./payloadReaders.ts";

export interface EventSection {
  readonly id: string;
  readonly label: string;
}

/**
 * True when a `request` key was present but carried no field worth showing.
 * Lives here rather than beside the panel so the nav entry and the panel that
 * entry points at cannot disagree: `EventContextPanels` imports this one.
 */
export function isRequestEmpty(request: HttpRequest): boolean {
  return request.method === "" && request.url === "" && request.query === "" && request.headers.length === 0;
}

export function cspViolationCard(event: EventDetail, fields: EventPayloadFields): CspViolation | null {
  return event.symbolicated_exception === null ? fields.csp : null;
}

/**
 * The event panel's jump-nav entries, in the exact order those panels render.
 *
 * Takes the payload already read by {@link readPayloadFields}, so the nav
 * costs no second parse of an event the panels below it are about to render
 * from.
 *
 * The trace leads because "where did it break" is the first question anyone
 * arriving from an alert asks; breadcrumbs follow it as the answer to "what
 * led there".
 *
 * Every panel below always renders a card except the ones gated here: those
 * render nothing at all when their data is absent (User, Request, Tags,
 * Contexts, SDK, Additional data, Dependencies, Request timeline, and the
 * stack trace of an event captured as a message). Breadcrumbs and Raw payload
 * always render. A CSP violation with no exception renders its own card in the
 * stack trace's place. A section belongs here
 * exactly when its card is in the DOM, so each condition below must mirror
 * the panel's own render guard rather than approximate it.
 */
export function buildEventSections(
  event: EventDetail,
  fields: EventPayloadFields
): readonly EventSection[] {
  const { user, request, contexts, sdk, tags, extra, modules } = fields;

  return [
    ...(cspViolationCard(event, fields) !== null ? [{ id: "section-csp", label: "CSP violation" }] : []),
    ...(event.symbolicated_exception !== null ? [{ id: "section-stack-trace", label: "Stack trace" }] : []),
    { id: "section-breadcrumbs", label: "Breadcrumbs" },
    ...(user !== null && !user.isEmpty ? [{ id: "section-user", label: "User" }] : []),
    ...(request !== null && !isRequestEmpty(request) ? [{ id: "section-request", label: "Request" }] : []),
    ...(tags.length > 0 ? [{ id: "section-tags", label: "Tags" }] : []),
    ...(contexts.length > 0 ? [{ id: "section-contexts", label: "Contexts" }] : []),
    ...(sdk !== null ? [{ id: "section-sdk", label: "SDK" }] : []),
    ...(extra.length > 0 ? [{ id: "section-extra", label: "Additional data" }] : []),
    ...(modules.length > 0 ? [{ id: "section-modules", label: "Dependencies" }] : []),
    ...(event.request_id !== null ? [{ id: "section-timeline", label: "Request timeline" }] : []),
    { id: "section-raw-payload", label: "Raw payload" }
  ];
}
