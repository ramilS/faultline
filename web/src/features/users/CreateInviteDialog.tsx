import { Copy, Link2 } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";

import type { Group } from "@/api";
import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { messageFor } from "@/errors";
import { copyToClipboard } from "@/lib/clipboard";

const NO_GROUP = "none";
const EXPIRY_OPTIONS = [1, 7, 14, 30] as const;
const DEFAULT_EXPIRY_DAYS = 7;
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+$/;

interface CreateInviteDialogProps {
  onCreated: () => void;
}

export function CreateInviteDialog({ onCreated }: CreateInviteDialogProps) {
  const [open, setOpen] = useState(false);
  const [email, setEmail] = useState("");
  const [groupValue, setGroupValue] = useState(NO_GROUP);
  const [expiryDays, setExpiryDays] = useState(DEFAULT_EXPIRY_DAYS);
  const [groups, setGroups] = useState<Group[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [link, setLink] = useState<string | null>(null);

  useEffect(() => {
    if (!open) {
      return;
    }
    let active = true;
    api
      .listGroups()
      .then((loaded) => active && setGroups(loaded))
      .catch((caught: unknown) => active && setError(`Groups could not be loaded: ${messageFor(caught)}`));
    return () => {
      active = false;
    };
  }, [open]);

  const close = () => {
    setOpen(false);
    setEmail("");
    setGroupValue(NO_GROUP);
    setExpiryDays(DEFAULT_EXPIRY_DAYS);
    setError(null);
    setLink(null);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = email.trim();
    if (!EMAIL_PATTERN.test(trimmed)) {
      setError("Enter the email address of the person you invite.");
      return;
    }
    setError(null);
    setSubmitting(true);
    try {
      const created = await api.createInvite({
        email: trimmed,
        group_id: groupValue === NO_GROUP ? null : Number(groupValue),
        expires_in_days: expiryDays
      });
      setLink(`${window.location.origin}${created.path}`);
      onCreated();
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => (next ? setOpen(true) : close())}>
      <DialogTrigger asChild>
        <Button size="sm" variant="outline">
          <Link2 aria-hidden="true" />
          Invite by link
        </Button>
      </DialogTrigger>
      <DialogContent>
        {link === null ? (
          <form onSubmit={(event) => void submit(event)} noValidate>
            <DialogHeader>
              <DialogTitle>Invite by link</DialogTitle>
              <DialogDescription>
                The person opens the link, chooses a name and password and joins as a member. The link works once.
              </DialogDescription>
            </DialogHeader>

            <div className="space-y-4 py-4">
              {error !== null && (
                <p role="alert" className="text-destructive text-sm">
                  {error}
                </p>
              )}
              <div className="space-y-2">
                <Label htmlFor="invite-email">Email</Label>
                <Input
                  id="invite-email"
                  type="email"
                  autoComplete="off"
                  value={email}
                  onChange={(event) => {
                    setEmail(event.target.value);
                    setError(null);
                  }}
                  autoFocus
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="invite-group">Group</Label>
                <Select value={groupValue} onValueChange={setGroupValue}>
                  <SelectTrigger id="invite-group" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NO_GROUP}>No group</SelectItem>
                    {groups.map((group) => (
                      <SelectItem key={group.id} value={String(group.id)}>
                        {group.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-2">
                <Label htmlFor="invite-expiry">Link expires after</Label>
                <Select value={String(expiryDays)} onValueChange={(value) => setExpiryDays(Number(value))}>
                  <SelectTrigger id="invite-expiry" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {EXPIRY_OPTIONS.map((days) => (
                      <SelectItem key={days} value={String(days)}>
                        {days === 1 ? "1 day" : `${days} days`}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? "Creating…" : "Create link"}
              </Button>
            </DialogFooter>
          </form>
        ) : (
          <>
            <DialogHeader>
              <DialogTitle>Invite link</DialogTitle>
              <DialogDescription>
                Send it through a channel you trust. It is shown only now; revoke the invite if it leaks.
              </DialogDescription>
            </DialogHeader>
            <code aria-label="Invite link" className="bg-muted my-4 block rounded-md p-3 font-mono text-sm break-all select-all">
              {link}
            </code>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => void copyToClipboard(link, "Invite link")}>
                <Copy aria-hidden="true" />
                Copy
              </Button>
              <Button type="button" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
