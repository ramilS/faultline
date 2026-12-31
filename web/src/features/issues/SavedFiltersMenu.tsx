import { Bookmark, Check, ChevronDown, Trash2, Users } from "lucide-react";
import { useCallback, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import type { SavedFilter } from "@/api";
import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { searchParamsFromFilters, type StreamFilters } from "@/lib/issueFilters";

export const MAX_SAVED_FILTER_NAME_LENGTH = 100;
const NAME_INPUT_ID = "saved-filter-name";
const SHARE_ID = "saved-filter-share";

interface SavedFiltersMenuProps {
  /** null is the every-project list, whose filters cannot be shared. */
  slug: string | null;
  filters: StreamFilters;
}

export function SavedFiltersMenu({ slug, filters }: SavedFiltersMenuProps) {
  const [, setSearchParams] = useSearchParams();
  const load = useCallback(() => api.listSavedFilters(slug), [slug]);
  const saved = useAsyncResource(load);
  const [saveOpen, setSaveOpen] = useState(false);
  const current = searchParamsFromFilters(filters).toString();

  const remove = async (filter: SavedFilter) => {
    try {
      await api.deleteSavedFilter(filter.id);
      toast.success(`Deleted “${filter.name}”.`, { action: { label: "Undo", onClick: () => void restore(filter) } });
      await saved.reload({ silent: true });
    } catch (caught) {
      toast.error(messageFor(caught));
    }
  };

  const restore = async ({ name, query, shared }: SavedFilter) => {
    try {
      await api.createSavedFilter(slug, { name, query, shared });
      await saved.reload({ silent: true });
    } catch (caught) {
      toast.error(messageFor(caught));
    }
  };

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm">
            <Bookmark aria-hidden="true" />
            <span className="max-sm:sr-only">Saved filters</span>
            <ChevronDown className="text-muted-foreground" aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-72">
          {saved.state.status === "loading" && <DropdownMenuLabel className="text-muted-foreground font-normal">Loading…</DropdownMenuLabel>}
          {saved.state.status === "failed" && (
            <DropdownMenuLabel role="alert" className="text-level-error font-normal">
              {saved.state.message}
            </DropdownMenuLabel>
          )}
          {saved.state.status === "ready" && saved.state.value.length === 0 && (
            <DropdownMenuLabel className="text-muted-foreground font-normal">No saved filters yet</DropdownMenuLabel>
          )}
          {saved.state.status === "ready" &&
            saved.state.value.map((filter) => (
              <div key={filter.id} className="flex items-center">
                <DropdownMenuItem
                  onSelect={() => setSearchParams(new URLSearchParams(filter.query))}
                  className="min-w-0 flex-1"
                >
                  <Check
                    aria-hidden="true"
                    className={filter.query === current ? "size-4 shrink-0" : "size-4 shrink-0 opacity-0"}
                  />
                  <span className="min-w-0 flex-1 truncate" title={filter.name}>
                    {filter.name}
                  </span>
                  {filter.shared && (
                    <Users
                      aria-label={filter.mine ? "Shared with the project" : `Shared by ${filter.author.name}`}
                      className="text-muted-foreground size-3.5 shrink-0"
                    />
                  )}
                </DropdownMenuItem>
                {filter.mine && (
                  <DropdownMenuItem
                    aria-label={`Delete ${filter.name}`}
                    title={`Delete ${filter.name}`}
                    onSelect={() => void remove(filter)}
                    className="text-muted-foreground shrink-0"
                  >
                    <Trash2 className="size-3.5" aria-hidden="true" />
                  </DropdownMenuItem>
                )}
              </div>
            ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => setSaveOpen(true)}>Save current filters…</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog open={saveOpen} onOpenChange={setSaveOpen}>
        <DialogContent className="sm:max-w-md">
          {saveOpen && (
            <SaveFilterForm
              slug={slug}
              query={current}
              onCancel={() => setSaveOpen(false)}
              onSaved={(filter) => {
                setSaveOpen(false);
                toast.success(`Saved “${filter.name}”.`);
                void saved.reload({ silent: true });
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}

function SaveFilterForm({
  slug,
  query,
  onCancel,
  onSaved
}: {
  slug: string | null;
  query: string;
  onCancel: () => void;
  onSaved: (filter: SavedFilter) => void;
}) {
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const trimmed = name.trim();

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (trimmed === "") {
      return;
    }
    setSaving(true);
    setError(null);
    try {
      onSaved(await api.createSavedFilter(slug, { name: trimmed, query, shared }));
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={(event) => void submit(event)} className="space-y-4">
      <DialogHeader>
        <DialogTitle>Save filters</DialogTitle>
        <DialogDescription>
          {slug === null
            ? "Saves the current filters of All issues for you."
            : "Saves the current filters of this project's issues for you."}
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-2">
        <Label htmlFor={NAME_INPUT_ID}>Name</Label>
        <Input
          id={NAME_INPUT_ID}
          value={name}
          maxLength={MAX_SAVED_FILTER_NAME_LENGTH}
          autoFocus
          onChange={(event) => setName(event.target.value)}
        />
      </div>
      {slug !== null && (
        <div className="flex items-center gap-2">
          <Checkbox id={SHARE_ID} checked={shared} onCheckedChange={(checked) => setShared(checked === true)} />
          <Label htmlFor={SHARE_ID} className="font-normal">
            Share with everyone who can see this project
          </Label>
        </div>
      )}
      {error !== null && (
        <p role="alert" className="text-level-error text-sm">
          {error}
        </p>
      )}
      <DialogFooter className="gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={saving || trimmed === ""}>
          Save
        </Button>
      </DialogFooter>
    </form>
  );
}
