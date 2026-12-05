import { DetailSection } from "./DetailSection";
import type { CspViolation } from "./payloadReaders";

interface CspViolationPanelProps {
  violation: CspViolation;
}

function sourceLocation(violation: CspViolation): string {
  if (violation.sourceFile === "") {
    return "";
  }
  const position = [violation.lineNumber, violation.columnNumber].filter((part) => part !== null).join(":");
  return position === "" ? violation.sourceFile : `${violation.sourceFile}:${position}`;
}

export function CspViolationPanel({ violation }: CspViolationPanelProps) {
  return (
    <DetailSection id="section-csp" title="CSP violation">
      <dl className="divide-y text-sm">
        <CspField label="Effective directive" value={violation.effectiveDirective} />
        <CspField label="Blocked URI" value={violation.blockedUri} />
        <CspField label="Document URI" value={violation.documentUri} />
        <CspField label="Source" value={sourceLocation(violation)} />
        <CspField label="Disposition" value={violation.disposition} />
        <CspField label="Violated directive" value={violation.violatedDirective} />
        <CspField label="Sample" value={violation.sample} />
        <CspField label="Original policy" value={violation.originalPolicy} />
      </dl>
    </DetailSection>
  );
}

function CspField({ label, value }: { label: string; value: string }) {
  if (value === "") {
    return null;
  }

  return (
    <div className="grid grid-cols-[10rem_1fr] items-baseline gap-x-3 py-1.5 first:pt-0">
      <dt className="text-muted-foreground shrink-0">{label}</dt>
      <dd className="min-w-0 font-mono text-xs break-all">{value}</dd>
    </div>
  );
}
