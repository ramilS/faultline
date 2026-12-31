import { useCallback, useEffect, useState } from "react";

import { fetchAuthProviders, type Group, type Invite, type ListedUser, type ManagedUser } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { STACKED_ROWS_BELOW_MD } from "@/components/stackedTable";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useSession } from "@/features/auth/SessionProvider";
import { ChangeNameDialog } from "@/features/users/ChangeNameDialog";
import { CreateInviteDialog } from "@/features/users/CreateInviteDialog";
import { CreateUserDialog } from "@/features/users/CreateUserDialog";
import { DeactivateUserDialog } from "@/features/users/DeactivateUserDialog";
import { ReactivateUserDialog } from "@/features/users/ReactivateUserDialog";
import { InvitesTable } from "@/features/users/InvitesTable";
import { ResetMfaDialog } from "@/features/users/ResetMfaDialog";
import { SetPasswordDialog } from "@/features/users/SetPasswordDialog";
import { UserRow } from "@/features/users/UserRow";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

/**
 * Owner-only account administration. Reachable only through `RequireOwner`
 * (see `web/src/app/RequireOwner.tsx`), which is the actual access gate —
 * this component assumes it is already an owner's screen.
 *
 * No empty state: the signed-in owner is always in the list, so `ready` with
 * zero rows cannot happen — unlike KeysPage, which this screen otherwise
 * mirrors for loading and failure.
 */
export function UsersPage() {
  const { session, renameSelf } = useSession();
  useDocumentTitle("Users");
  const { state, reload } = useAsyncResource<ListedUser[]>(useCallback(() => api.listUsers(), []));
  const invites = useAsyncResource<{ invites: Invite[]; groups: Group[] }>(
    useCallback(async () => {
      const [loadedInvites, groups] = await Promise.all([api.listInvites(), api.listGroups()]);
      return { invites: loadedInvites, groups };
    }, [])
  );
  const [renameTarget, setRenameTarget] = useState<ManagedUser | null>(null);
  const [passwordTarget, setPasswordTarget] = useState<ManagedUser | null>(null);
  const [deactivateTarget, setDeactivateTarget] = useState<ManagedUser | null>(null);
  const [reactivateTarget, setReactivateTarget] = useState<ManagedUser | null>(null);
  const [resetMfaTarget, setResetMfaTarget] = useState<ManagedUser | null>(null);

  const [membersUseSSOOnly, setMembersUseSSOOnly] = useState(false);
  useEffect(() => {
    let active = true;
    fetchAuthProviders()
      .then((providers) => active && setMembersUseSSOOnly(providers.sso?.required_for_members === true))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);

  const selfId = session.state === "authenticated" ? session.user.id : null;

  const rename = async (user: ManagedUser, name: string) => {
    if (user.id === selfId) {
      await renameSelf(name);
    } else {
      await api.patchUser(user.id, { name });
    }
    await reload({ silent: true });
  };

  return (
    <>
      <PageHeader title="Users">
        <CreateInviteDialog onCreated={() => void invites.reload({ silent: true })} />
        {!membersUseSSOOnly && <CreateUserDialog onCreated={() => void reload({ silent: true })} />}
      </PageHeader>

      <div className="space-y-4 p-4 sm:p-6">
        {state.status === "loading" && (
          <div className="space-y-2">
            {[0, 1, 2].map((row) => (
              <Skeleton key={row} className="h-12 w-full" />
            ))}
          </div>
        )}

        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}

        {state.status === "ready" && (
          <Table className={STACKED_ROWS_BELOW_MD}>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Email</TableHead>
                <TableHead>Role</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="w-0 text-right">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {state.value.filter((user) => user.kind === "human").map((user) => (
                <UserRow
                  key={user.id}
                  user={user}
                  isSelf={user.id === selfId}
                  onRenameRequested={setRenameTarget}
                  onSetPasswordRequested={membersUseSSOOnly ? undefined : setPasswordTarget}
                  onDeactivateRequested={setDeactivateTarget}
                  onReactivateRequested={setReactivateTarget}
                  onResetMfaRequested={setResetMfaTarget}
                />
              ))}
            </TableBody>
          </Table>
        )}

        <section aria-labelledby="invites-heading" className="space-y-2 pt-4">
          <h2 id="invites-heading" className="text-sm font-semibold">
            Invites
          </h2>
          {invites.state.status === "loading" && <Skeleton className="h-12 w-full" />}
          {invites.state.status === "failed" && (
            <ErrorState message={invites.state.message} onRetry={() => void invites.reload()} />
          )}
          {invites.state.status === "ready" &&
            (invites.state.value.invites.length === 0 ? (
              <p className="text-muted-foreground text-sm">No invites yet. Invite someone by link to let them set up their own account.</p>
            ) : (
              <InvitesTable
                invites={invites.state.value.invites}
                groups={invites.state.value.groups}
                onChanged={() => void invites.reload({ silent: true })}
              />
            ))}
        </section>
      </div>

      {renameTarget !== null && (
        <ChangeNameDialog
          title={`Rename ${renameTarget.email}`}
          currentName={renameTarget.name}
          onSave={(name) => rename(renameTarget, name)}
          onClose={() => setRenameTarget(null)}
        />
      )}
      <SetPasswordDialog target={passwordTarget} onClose={() => setPasswordTarget(null)} />
      <DeactivateUserDialog
        target={deactivateTarget}
        onClose={() => setDeactivateTarget(null)}
        onDeactivated={() => void reload({ silent: true })}
      />
      <ReactivateUserDialog
        target={reactivateTarget}
        onClose={() => setReactivateTarget(null)}
        onReactivated={() => void reload({ silent: true })}
      />
      <ResetMfaDialog
        target={resetMfaTarget}
        onClose={() => setResetMfaTarget(null)}
        onReset={() => void reload({ silent: true })}
      />
    </>
  );
}
