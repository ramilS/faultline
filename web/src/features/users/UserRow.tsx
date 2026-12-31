import { Ban, Pencil } from "lucide-react";

import type { ListedUser, ManagedUser } from "@/api";
import { RelativeTime } from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

interface UserRowProps {
  user: ListedUser;
  isSelf: boolean;
  onRenameRequested: (user: ManagedUser) => void;
  /** Omitted when members cannot have a password (members sign in only with SSO). */
  onSetPasswordRequested?: (user: ManagedUser) => void;
  onDeactivateRequested: (user: ManagedUser) => void;
  onReactivateRequested: (user: ManagedUser) => void;
  onResetMfaRequested: (user: ManagedUser) => void;
}

export function UserRow({
  user,
  isSelf,
  onRenameRequested,
  onSetPasswordRequested,
  onDeactivateRequested,
  onReactivateRequested,
  onResetMfaRequested
}: UserRowProps) {
  const deactivatedAt = user.deactivated_at;
  const isDeactivated = deactivatedAt !== null;

  return (
    <TableRow className={cn(isDeactivated && "text-muted-foreground")}>
      <TableCell className="font-medium">
        {user.name}
        {isSelf && <span className="text-muted-foreground font-normal"> (you)</span>}
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="text-muted-foreground ml-1 size-7"
          onClick={() => onRenameRequested(user)}
          aria-label={`Rename ${user.email}`}
        >
          <Pencil className="size-3.5" aria-hidden="true" />
        </Button>
      </TableCell>

      <TableCell className="max-w-0 truncate" title={user.email}>
        {user.email}
      </TableCell>

      <TableCell className="capitalize">{user.role}</TableCell>

      <TableCell>
        {deactivatedAt !== null && (
          <span className="flex items-center gap-2">
            <Badge variant="outline">
              <Ban aria-hidden="true" />
              Deactivated
            </Badge>
            <RelativeTime iso={deactivatedAt} className="text-muted-foreground text-xs" />
          </span>
        )}
      </TableCell>

      <TableCell className="text-right">
        {/* The signed-in user's own row offers no action here — the server
            rejects both self-deactivation and self-password-reset by design
            — so the cell is empty rather than a disabled control with no
            stated reason. */}
        {!isSelf && isDeactivated && (
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              size="sm"
              onClick={() => onReactivateRequested(user)}
              aria-label={`Reactivate ${user.email}`}
            >
              Reactivate
            </Button>
          </div>
        )}
        {!isSelf && !isDeactivated && (
          <div className="flex justify-end gap-2">
            {user.mfa_enabled && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onResetMfaRequested(user)}
                aria-label={`Reset two-factor authentication for ${user.email}`}
              >
                Reset 2FA
              </Button>
            )}
            {onSetPasswordRequested !== undefined && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => onSetPasswordRequested(user)}
                aria-label={`Set password for ${user.email}`}
              >
                Set password
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => onDeactivateRequested(user)}
              aria-label={`Deactivate ${user.email}`}
            >
              Deactivate
            </Button>
          </div>
        )}
      </TableCell>
    </TableRow>
  );
}
