import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";

import type { IssueTasks, TrackerChoice, TrackerLink } from "@/api";
import { api } from "@/apiClient";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { existingTask, hasRunningCreation, taskFailure, taskLabel, taskPlace, withTask, type TaskFailure } from "./taskLinks";

const RUNNING_CREATION_POLL_MS = 5000;

export type UnsettledTask =
  | { readonly kind: "failed"; readonly tracker: TrackerChoice; readonly failure: TaskFailure }
  | { readonly kind: "interrupted"; readonly link: TrackerLink };

export function useIssueTasks(issueId: number) {
  const { state, reload, replace } = useAsyncResource<IssueTasks>(useCallback(() => api.getIssueTasks(issueId), [issueId]));
  const [creatingIn, setCreatingIn] = useState<TrackerChoice | null>(null);
  const [unsettled, setUnsettled] = useState<UnsettledTask | null>(null);
  const tasks = state.status === "ready" ? state.value : null;

  useEffect(() => {
    if (tasks === null || !hasRunningCreation(tasks)) {
      return;
    }
    const timer = setTimeout(() => void reload({ silent: true }), RUNNING_CREATION_POLL_MS);
    return () => clearTimeout(timer);
  }, [tasks, reload]);

  const show = (link: TrackerLink) => {
    if (tasks !== null) {
      replace(withTask(tasks, link));
    }
  };

  const showExisting = (link: TrackerLink) => {
    show(link);
    toast.info(
      link.state === "pending"
        ? `A task in ${taskPlace(link)} is already being created.`
        : `This issue already has ${taskLabel(link)} in ${taskPlace(link)}.`
    );
  };

  // LinkRepository.Reserve and Attach replace an interrupted creation in the same
  // tracker, but not one that came with a merged issue or whose tracker is gone.
  const dropInterrupted = async (interrupted: TrackerLink | null) => {
    if (interrupted === null) {
      return;
    }
    try {
      const { links } = await api.getIssueTasks(issueId);
      if (links.some((link) => link.id === interrupted.id)) {
        await api.unlinkIssueTask(issueId, interrupted.id);
      }
    } catch (caught) {
      toast.error(`The interrupted task's notice was not removed: ${messageFor(caught)}`);
    }
  };

  const create = async (tracker: TrackerChoice, interrupted: TrackerLink | null = null) => {
    setCreatingIn(tracker);
    setUnsettled(null);
    try {
      const link = await api.createIssueTask(issueId, tracker.id);
      show(link);
      toast.success(`Created ${taskLabel(link)} in ${tracker.name}.`);
      await dropInterrupted(interrupted);
    } catch (caught) {
      const existing = existingTask(caught);
      const failure = taskFailure(caught);
      if (existing !== null) {
        showExisting(existing);
      } else if (failure !== null) {
        setUnsettled({ kind: "failed", tracker, failure });
      } else {
        toast.error(`Task in ${tracker.name}: ${messageFor(caught)}`);
      }
    } finally {
      setCreatingIn(null);
      await reload({ silent: true });
    }
  };

  const attach = async (url: string, integrationId: number | null, interrupted: TrackerLink | null = null) => {
    try {
      const link = await api.attachIssueTask(issueId, url, integrationId);
      show(link);
      toast.success("Task attached.");
      await dropInterrupted(interrupted);
    } catch (caught) {
      const existing = existingTask(caught);
      if (existing === null) {
        throw caught;
      }
      showExisting(existing);
    }
    setUnsettled(null);
    await reload({ silent: true });
  };

  const unlink = async (link: TrackerLink) => {
    await api.unlinkIssueTask(issueId, link.id);
    setUnsettled(null);
    await reload({ silent: true });
  };

  return { state, reload, creatingIn, unsettled, setUnsettled, create, attach, unlink };
}
