import { History, Pencil, Send, Trash2 } from "lucide-react";

import type { NotificationChannel } from "@/api";
import { BrandIcon } from "@/components/BrandIcon";
import { RelativeTime } from "@/components/RelativeTime";
import { STACKED_ROWS_BELOW_MD } from "@/components/stackedTable";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { CHANNEL_KINDS, channelHealth, describeTriggers } from "@/features/settings/notificationChannelFormModel";
import { describeProjects } from "@/features/settings/sharedScope";

interface NotificationChannelListProps {
  channels: readonly NotificationChannel[];
  /** The channel whose test message is in flight, so its button can say so. */
  testingId: number | null;
  onTest: (channel: NotificationChannel) => void;
  onShowDeliveries: (channel: NotificationChannel) => void;
  onEdit: (channel: NotificationChannel) => void;
  onDelete: (channel: NotificationChannel) => void;
}

export function NotificationChannelList({ channels, testingId, onTest, onShowDeliveries, onEdit, onDelete }: NotificationChannelListProps) {
  return (
    <Table className={STACKED_ROWS_BELOW_MD}>
      <ChannelTableHeader />
      <TableBody>
        {channels.map((channel) => (
          <TableRow key={channel.id}>
            <ChannelCells channel={channel} />
            <TableCell className="w-0">
              <div className="flex items-center justify-end gap-1">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={testingId !== null}
                  onClick={() => onTest(channel)}
                  aria-label={`Send a test message to ${channel.name}`}
                >
                  <Send aria-hidden="true" />
                  {testingId === channel.id ? "Sending…" : "Test"}
                </Button>
                <DeliveriesButton channel={channel} onShowDeliveries={onShowDeliveries} />
                <Button type="button" variant="ghost" size="icon-sm" aria-label={`Edit ${channel.name}`} onClick={() => onEdit(channel)}>
                  <Pencil aria-hidden="true" />
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={`Delete ${channel.name}`}
                  onClick={() => onDelete(channel)}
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

interface SharedChannelListProps {
  channels: readonly NotificationChannel[];
  onShowDeliveries: (channel: NotificationChannel) => void;
}

export function SharedChannelList({ channels, onShowDeliveries }: SharedChannelListProps) {
  return (
    <Table className={STACKED_ROWS_BELOW_MD}>
      <ChannelTableHeader />
      <TableBody>
        {channels.map((channel) => (
          <TableRow key={channel.id}>
            <ChannelCells channel={channel} />
            <TableCell className="w-0 text-right">
              <DeliveriesButton channel={channel} onShowDeliveries={onShowDeliveries} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function ChannelTableHeader() {
  return (
    <TableHeader>
      <TableRow>
        <TableHead>Channel</TableHead>
        <TableHead>Sends</TableHead>
        <TableHead>Last delivery</TableHead>
        <TableHead className="w-0 text-right">
          <span className="sr-only">Actions</span>
        </TableHead>
      </TableRow>
    </TableHeader>
  );
}

function DeliveriesButton({ channel, onShowDeliveries }: { channel: NotificationChannel; onShowDeliveries: (channel: NotificationChannel) => void }) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={`Deliveries to ${channel.name}`}
      onClick={() => onShowDeliveries(channel)}
    >
      <History aria-hidden="true" />
    </Button>
  );
}

function ChannelCells({ channel }: { channel: NotificationChannel }) {
  return (
    <>
      <TableCell className="max-w-0">
        <div className="flex items-center gap-2">
          <span className="truncate font-medium">{channel.name}</span>
          <Badge variant="outline">
            <BrandIcon category="channel" value={channel.kind} />
            {CHANNEL_KINDS[channel.kind].label}
          </Badge>
          {!channel.enabled && <Badge variant="secondary">Off</Badge>}
        </div>
        <code className="text-muted-foreground block truncate font-mono text-xs" title={channel.target}>
          {channel.target}
        </code>
        {channel.proxy !== null && (
          <code className="text-muted-foreground block truncate font-mono text-xs" title={channel.proxy}>
            via {channel.proxy}
          </code>
        )}
      </TableCell>
      <TableCell className="text-muted-foreground text-xs">
        <ChannelFilters channel={channel} />
      </TableCell>
      <TableCell className="max-w-0 text-xs">
        <DeliveryStatus channel={channel} />
      </TableCell>
    </>
  );
}

function ChannelFilters({ channel }: { channel: NotificationChannel }) {
  const projects = describeProjects(channel);
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1">
      {projects !== null && <span>{projects}</span>}
      <span>{describeTriggers(channel)}</span>
      <span>{channel.min_level} and above</span>
      <span>{channel.environments.length === 0 ? "any environment" : channel.environments.join(", ")}</span>
      {channel.tag_filters.map((filter) => (
        <span key={`${filter.key}=${filter.value}`}>
          {filter.key}={filter.value}
        </span>
      ))}
    </div>
  );
}

function DeliveryStatus({ channel }: { channel: NotificationChannel }) {
  const health = channelHealth(channel);
  switch (health.state) {
    case "idle":
      return <span className="text-muted-foreground">Nothing sent yet</span>;
    case "ok":
      return (
        <span className="text-muted-foreground">
          Delivered <RelativeTime iso={health.at} />
        </span>
      );
    case "failing":
      return (
        <span className="text-destructive block truncate" title={health.message}>
          Failed <RelativeTime iso={health.at} />: {health.message}
        </span>
      );
  }
}
