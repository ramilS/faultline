import { useCallback, useState, type FormEvent } from "react";
import { Link, Navigate, useParams } from "react-router-dom";

import type { FixPromptPreview, FixPromptSettings } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useProjectName } from "@/features/projects/useProjectName";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useSaveForm } from "@/hooks/useSaveForm";

export function FixPromptPage() {
  const { slug } = useParams<{ slug: string }>();
  return slug === undefined ? <Navigate to="/projects" replace /> : <FixPromptScreen slug={slug} />;
}

function FixPromptScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Fix with AI · ${useProjectName(slug)}`);
  const { state, reload, replace } = useAsyncResource<FixPromptSettings>(
    useCallback(() => api.getFixPrompt(slug), [slug])
  );

  if (state.status === "failed" && state.notFound) {
    return <NotFoundPage />;
  }

  return (
    <>
      <PageHeader
        title="Fix with AI"
        description="The prompt the issue page's Fix with AI button copies for a coding assistant, filled from the selected event."
      />
      <div className="space-y-4 p-4 sm:p-6">
        {state.status === "loading" && <Skeleton className="h-64 w-full" />}
        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
        {state.status === "ready" && <FixPromptForm slug={slug} initial={state.value} onSaved={replace} />}
      </div>
    </>
  );
}

interface FixPromptFormProps {
  slug: string;
  initial: FixPromptSettings;
  onSaved: (saved: FixPromptSettings) => void;
}

function FixPromptForm({ slug, initial, onSaved }: FixPromptFormProps) {
  const [template, setTemplate] = useState(initial.template);
  const [preview, setPreview] = useState<FixPromptPreview | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const { submitting, error, saved, touch, submit: save } = useSaveForm();
  const length = [...template].length;
  const tooLong = length > initial.max_template_length;

  const edit = (next: string) => {
    setTemplate(next);
    setPreview(null);
    setPreviewError(null);
    touch();
  };

  const store = async (next: string | null) => {
    await save(async () => {
      const stored = await api.updateFixPrompt(slug, next);
      setTemplate(stored.template);
      onSaved(stored);
    });
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    await store(template);
  };

  const showPreview = async () => {
    setPreviewing(true);
    setPreviewError(null);
    try {
      setPreview(await api.previewFixPrompt(slug, template));
    } catch (caught) {
      setPreview(null);
      setPreviewError(messageFor(caught));
    } finally {
      setPreviewing(false);
    }
  };

  return (
    <form onSubmit={(event) => void submit(event)} className="max-w-3xl space-y-6">
      <div className="space-y-2">
        <div className="flex items-baseline justify-between gap-2">
          <Label htmlFor="fix-prompt-template">Template</Label>
          <span className={tooLong ? "text-destructive text-xs" : "text-muted-foreground text-xs"}>
            {length} / {initial.max_template_length}
          </span>
        </div>
        <textarea
          id="fix-prompt-template"
          value={template}
          onChange={(event) => edit(event.target.value)}
          rows={18}
          spellCheck={false}
          aria-describedby="fix-prompt-template-hint"
          className="border-input bg-background focus-visible:ring-ring/50 w-full rounded-md border px-3 py-2 font-mono text-sm shadow-xs outline-none focus-visible:ring-[3px]"
        />
        <p id="fix-prompt-template-hint" className="text-muted-foreground text-xs">
          Write variables as <code>{"{{name}}"}</code>. An empty value becomes <code>—</code>. The filled prompt is cut at
          32,000 characters. User identities, request headers, cookies and frame variables are never included.
        </p>
      </div>

      <section className="space-y-2">
        <h2 className="text-sm font-semibold">Variables</h2>
        <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[max-content_1fr]">
          {initial.variables.map((variable) => (
            <div key={variable.name} className="contents">
              <dt>
                <code>{`{{${variable.name}}}`}</code>
              </dt>
              <dd className="text-muted-foreground">{variable.description}</dd>
            </div>
          ))}
        </dl>
      </section>

      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
      {saved && (
        <p role="status" className="text-sm">
          Saved.
        </p>
      )}

      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={submitting || tooLong}>
          {submitting ? "Saving…" : "Save"}
        </Button>
        <Button type="button" variant="outline" disabled={previewing || tooLong} onClick={() => void showPreview()}>
          Preview with latest event
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={submitting || (!initial.custom && template === initial.default_template)}
          onClick={() => void store(null)}
        >
          Restore default
        </Button>
      </div>

      {previewError !== null && (
        <p role="alert" className="text-destructive text-sm">
          {previewError}
        </p>
      )}
      {preview !== null && <PreviewPanel slug={slug} preview={preview} />}
    </form>
  );
}

function PreviewPanel({ slug, preview }: { slug: string; preview: FixPromptPreview }) {
  if (preview.prompt === null || preview.issue_id === null) {
    return <p className="text-muted-foreground text-sm">This project has no events yet, so there is nothing to preview.</p>;
  }
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-semibold">
        Preview for{" "}
        <Link to={`/${slug}/issues/${preview.issue_id}`} className="underline underline-offset-2">
          issue {preview.issue_id}
        </Link>
      </h2>
      <pre
        aria-label="Prompt preview"
        className="bg-muted max-h-[60vh] overflow-auto rounded-md p-3 font-mono text-xs leading-5 whitespace-pre-wrap"
      >
        {preview.prompt}
      </pre>
    </section>
  );
}
