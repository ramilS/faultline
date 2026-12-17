import { Sparkles } from "lucide-react";
import { useState } from "react";

import { BrandIcon } from "@/components/BrandIcon";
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
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { CopyButton } from "@/features/issue-detail/CopyButton";

import { SETUP_PLATFORMS, type SetupPlatform, buildSetupPrompt, setupPlatformFor } from "./setupPrompt";

interface SetupWithAiDialogProps {
  slug: string;
  projectPlatform: string | undefined;
  dsn: string | null;
}

export function SetupWithAiDialog(props: SetupWithAiDialogProps) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button type="button" variant="outline" size="sm">
          <Sparkles aria-hidden="true" />
          Set up with AI
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <SetupPromptBody {...props} />
      </DialogContent>
    </Dialog>
  );
}

function SetupPromptBody({ slug, projectPlatform, dsn }: SetupWithAiDialogProps) {
  const [platform, setPlatform] = useState<SetupPlatform>(() => setupPlatformFor(projectPlatform));
  const prompt = buildSetupPrompt({ platform, origin: window.location.origin, slug, dsn });

  return (
    <>
      <DialogHeader>
        <DialogTitle>Set up with AI</DialogTitle>
        <DialogDescription>
          Paste this prompt into Claude Code, Cursor or another coding assistant opened in your repository. It installs
          the Sentry SDK, points it at this project, sets up release artifact uploads, and checks the setup with a test
          error.
        </DialogDescription>
      </DialogHeader>

      <div className="space-y-2">
        <Label htmlFor="setup-ai-platform">Platform</Label>
        <Select value={platform} onValueChange={(value) => setPlatform(value as SetupPlatform)}>
          <SelectTrigger id="setup-ai-platform" className="w-full sm:w-64">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SETUP_PLATFORMS.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                <BrandIcon category="platform" value={option.value} />
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <pre
        aria-label="Setup prompt"
        className="bg-muted max-h-[50vh] overflow-auto rounded-md p-3 font-mono text-xs leading-5 whitespace-pre-wrap"
      >
        {prompt}
      </pre>

      {dsn === null && (
        <p className="text-muted-foreground text-xs">
          The DSN is left for the assistant to ask for: only an owner can see this project&apos;s keys.
        </p>
      )}

      <DialogFooter>
        <CopyButton value={prompt} label="Setup prompt" variant="default" size="sm">
          Copy prompt
        </CopyButton>
      </DialogFooter>
    </>
  );
}
