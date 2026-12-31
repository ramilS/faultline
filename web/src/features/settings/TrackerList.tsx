import { Eye, Pencil, Trash2 } from "lucide-react";

import type { TrackerIntegration } from "@/api";
import { TrackerIcon } from "@/components/TrackerIcon";
import { STACKED_ROWS_BELOW_MD } from "@/components/stackedTable";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { describeProjects } from "@/features/settings/notificationChannelFormModel";
import { describeDestination } from "@/features/settings/trackerFormModel";
import { TRACKER_KINDS } from "@/features/settings/trackerKinds";

interface TrackerListProps {
  integrations: readonly TrackerIntegration[];
  onPreview: (integration: TrackerIntegration) => void;
  onEdit: (integration: TrackerIntegration) => void;
  onDelete: (integration: TrackerIntegration) => void;
}

export function TrackerList({ integrations, onPreview, onEdit, onDelete }: TrackerListProps) {
  return (
    <Table className={STACKED_ROWS_BELOW_MD}>
      <TableHeader>
        <TableRow>
          <TableHead>Tracker</TableHead>
          <TableHead className="w-0 text-right">
            <span className="sr-only">Actions</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {integrations.map((integration) => (
          <TableRow key={integration.id}>
            <TableCell className="max-w-0">
              <TrackerSummary integration={integration} />
            </TableCell>
            <TableCell className="w-0">
              <div className="flex items-center justify-end gap-1">
                <Button type="button" variant="ghost" size="sm" aria-label={`Preview the request to ${integration.name}`} onClick={() => onPreview(integration)}>
                  <Eye aria-hidden="true" />
                  Preview
                </Button>
                <Button type="button" variant="ghost" size="icon-sm" aria-label={`Edit ${integration.name}`} onClick={() => onEdit(integration)}>
                  <Pencil aria-hidden="true" />
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Delete ${integration.name}`}
                  onClick={() => onDelete(integration)}
                >
                  <Trash2 aria-hidden="true" />
                </Button>
              </div>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

export function SharedTrackerList({ integrations }: { integrations: readonly TrackerIntegration[] }) {
  return (
    <ul className="divide-border divide-y">
      {integrations.map((integration) => (
        <li key={integration.id} className="min-w-0 px-2 py-2 text-sm">
          <TrackerSummary integration={integration} />
        </li>
      ))}
    </ul>
  );
}

function TrackerSummary({ integration }: { integration: TrackerIntegration }) {
  const destination = describeDestination(integration);
  const projects = describeProjects(integration);
  return (
    <>
      <div className="flex items-center gap-2">
        <span className="truncate font-medium">{integration.name}</span>
        <Badge variant="outline">
          <TrackerIcon kind={integration.kind} icon={integration.settings.icon} className="[&_svg]:size-3" />
          {TRACKER_KINDS[integration.kind].label}
        </Badge>
        {!integration.enabled && <Badge variant="secondary">Off</Badge>}
      </div>
      <code className="text-muted-foreground block truncate font-mono text-xs" title={destination}>
        {destination}
      </code>
      {projects !== null && <p className="text-muted-foreground truncate text-xs">{projects}</p>}
    </>
  );
}
