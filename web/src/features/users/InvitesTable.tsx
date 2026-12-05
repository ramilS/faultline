import { useState } from "react";
import { toast } from "sonner";

import type { Group, Invite, InviteStatus } from "@/api";
import { api } from "@/apiClient";
import { STACKED_ROWS_BELOW_MD } from "@/components/stackedTable";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { messageFor } from "@/errors";
import { absoluteTime } from "@/lib/time";

const STATUS_LABELS: Record<InviteStatus, string> = {
  pending: "Pending",
  accepted: "Accepted",
  revoked: "Revoked",
  expired: "Expired"
};

interface InvitesTableProps {
  invites: readonly Invite[];
  groups: readonly Group[];
  onChanged: () => void;
}

export function InvitesTable({ invites, groups, onChanged }: InvitesTableProps) {
  const [revoking, setRevoking] = useState<number | null>(null);

  const revoke = async (invite: Invite) => {
    setRevoking(invite.id);
    try {
      await api.revokeInvite(invite.id);
      toast.success(`Invite for ${invite.email} revoked`);
      onChanged();
    } catch (caught) {
      toast.error(`The invite could not be revoked: ${messageFor(caught)}`);
    } finally {
      setRevoking(null);
    }
  };

  const groupName = (id: number | null) => (id === null ? "—" : (groups.find((group) => group.id === id)?.name ?? "—"));

  return (
    <Table className={STACKED_ROWS_BELOW_MD}>
      <TableHeader>
        <TableRow>
          <TableHead>Email</TableHead>
          <TableHead>Group</TableHead>
          <TableHead>Status</TableHead>
          <TableHead>Expires</TableHead>
          <TableHead className="w-0 text-right">
            <span className="sr-only">Actions</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {invites.map((invite) => (
          <TableRow key={invite.id}>
            <TableCell className="max-w-0 truncate" title={invite.email}>
              {invite.email}
            </TableCell>
            <TableCell>{groupName(invite.group_id)}</TableCell>
            <TableCell>
              <Badge variant={invite.status === "pending" ? "secondary" : "outline"}>{STATUS_LABELS[invite.status]}</Badge>
            </TableCell>
            <TableCell>
              <time dateTime={invite.expires_at} className="text-muted-foreground text-xs whitespace-nowrap">
                {absoluteTime(invite.expires_at)}
              </time>
            </TableCell>
            <TableCell className="text-right">
              {invite.status === "pending" && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="text-destructive hover:text-destructive"
                  disabled={revoking === invite.id}
                  onClick={() => void revoke(invite)}
                >
                  Revoke
                </Button>
              )}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
