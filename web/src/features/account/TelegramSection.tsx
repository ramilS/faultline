import { useCallback, useState } from "react";
import { toast } from "sonner";

import type { Project, TelegramLink, TelegramLinkCode, TelegramStatus } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

const PROJECTS_SHOWN = 8;

interface TelegramSectionProps {
  isOwner: boolean;
}

interface TelegramState {
  status: TelegramStatus;
  projects: Project[];
}

export function TelegramSection({ isOwner }: TelegramSectionProps) {
  const { state, reload } = useAsyncResource<TelegramState>(
    useCallback(async () => {
      const [status, projects] = await Promise.all([api.getTelegramStatus(), api.listProjects()]);
      return { status, projects };
    }, [])
  );

  if (state.status === "loading") {
    return <Skeleton className="h-16 w-full" />;
  }
  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }

  const { status, projects } = state.value;
  const refresh = () => reload({ silent: true });
  if (status.link !== null) {
    return <LinkedTelegram link={status.link} personal={status.available} projects={projects} onChanged={refresh} />;
  }
  if (!status.available) {
    return (
      <p className="text-muted-foreground text-sm">
        Not available on this server.
        {isOwner && (
          <>
            {" "}
            To turn it on, set <code className="font-mono text-xs break-all">FAULTLINE_TELEGRAM_BOT_TOKEN</code> and restart
            Faultline.
          </>
        )}
      </p>
    );
  }
  return <LinkTelegram onChecked={refresh} />;
}

interface LinkTelegramProps {
  onChecked: () => Promise<void>;
}

function LinkTelegram({ onChecked }: LinkTelegramProps) {
  const [code, setCode] = useState<TelegramLinkCode | null>(null);
  const [pending, setPending] = useState(false);

  const createCode = async () => {
    setPending(true);
    try {
      setCode(await api.createTelegramLinkCode());
    } catch (caught) {
      toast.error(messageFor(caught));
    } finally {
      setPending(false);
    }
  };

  if (code === null) {
    return (
      <Button variant="outline" size="sm" disabled={pending} onClick={() => void createCode()}>
        Link Telegram
      </Button>
    );
  }

  const command = `/start ${code.code}`;
  return (
    <div className="space-y-3 text-sm">
      {code.deep_link !== null ? (
        <p>
          <a className="text-primary underline" href={code.deep_link} target="_blank" rel="noreferrer">
            Open @{code.bot_username} in Telegram
          </a>{" "}
          and press Start.
        </p>
      ) : (
        <p>
          Send <code className="bg-muted rounded px-1 font-mono break-all">{command}</code> to the Faultline
          Telegram bot in a private chat.
        </p>
      )}
      <p className="text-muted-foreground text-xs">
        The link works once and expires <RelativeTime iso={code.expires_at} />.
      </p>
      <Button variant="outline" size="sm" onClick={() => void onChecked()}>
        I have pressed Start
      </Button>
    </div>
  );
}

interface LinkedTelegramProps {
  link: TelegramLink;
  personal: boolean;
  projects: Project[];
  onChanged: () => Promise<void>;
}

function LinkedTelegram({ link, personal, projects, onChanged }: LinkedTelegramProps) {
  const [notifyAssigned, setNotifyAssigned] = useState(link.notify_assigned);
  const [subscribed, setSubscribed] = useState<string[]>(link.projects);
  const [allShown, setAllShown] = useState(false);
  const [pending, setPending] = useState(false);

  const act = async (operation: () => Promise<unknown>, success: string) => {
    setPending(true);
    try {
      await operation();
      toast.success(success);
      await onChanged();
    } catch (caught) {
      toast.error(messageFor(caught));
    } finally {
      setPending(false);
    }
  };

  const toggleProject = (slug: string, checked: boolean) =>
    setSubscribed((current) => (checked ? [...current, slug] : current.filter((value) => value !== slug)));
  const changed =
    notifyAssigned !== link.notify_assigned ||
    subscribed.length !== link.projects.length ||
    subscribed.some((slug) => !link.projects.includes(slug));
  const shownProjects = allShown
    ? projects
    : projects.filter((project, index) => index < PROJECTS_SHOWN || link.projects.includes(project.slug));
  const account = link.username !== "" ? `@${link.username}` : link.name || `id ${link.telegram_user_id}`;

  return (
    <div className="space-y-4 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p>
          Linked to <span className="font-medium">{account}</span> <RelativeTime iso={link.linked_at} />. Buttons under
          Faultline messages act as you.
        </p>
        <Button
          variant="outline"
          size="sm"
          disabled={pending}
          onClick={() => void act(() => api.unlinkTelegram(), "Telegram unlinked.")}
        >
          Unlink
        </Button>
      </div>

      {personal && (
        <fieldset className="space-y-2">
          <legend className="font-medium">Personal messages</legend>
          <PreferenceCheckbox
            id="telegram-notify-assigned"
            label="When an issue is assigned to me"
            checked={notifyAssigned}
            onChange={setNotifyAssigned}
          />
          {projects.length > 0 && <p className="text-muted-foreground text-xs">New issues and regressions in:</p>}
          {shownProjects.map((project) => (
            <PreferenceCheckbox
              key={project.slug}
              id={`telegram-project-${project.slug}`}
              label={project.name}
              checked={subscribed.includes(project.slug)}
              onChange={(checked) => toggleProject(project.slug, checked)}
            />
          ))}
          {shownProjects.length < projects.length && (
            <Button variant="link" size="sm" className="block h-auto p-0" onClick={() => setAllShown(true)}>
              Show all {projects.length} projects
            </Button>
          )}
          <Button
            size="sm"
            disabled={pending || !changed}
            onClick={() =>
              void act(
                () => api.setTelegramPreferences({ notify_assigned: notifyAssigned, projects: subscribed }),
                "Telegram preferences saved."
              )
            }
          >
            Save
          </Button>
        </fieldset>
      )}
    </div>
  );
}

interface PreferenceCheckboxProps {
  id: string;
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}

function PreferenceCheckbox({ id, label, checked, onChange }: PreferenceCheckboxProps) {
  return (
    <div className="flex items-center gap-2">
      <Checkbox
        id={id}
        aria-labelledby={`${id}-label`}
        checked={checked}
        onCheckedChange={(next) => onChange(next === true)}
      />
      <Label id={`${id}-label`} htmlFor={id} className="font-normal">
        {label}
      </Label>
    </div>
  );
}
