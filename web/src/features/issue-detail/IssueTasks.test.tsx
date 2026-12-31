import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const toasts = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn() }));
const sessionRole = vi.hoisted(() => ({ current: "member" }));

vi.mock("sonner", () => ({ toast: toasts }));
vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, role: sessionRole.current } } })
}));
vi.mock("@/apiClient", () => ({
  api: { getIssueTasks: vi.fn(), createIssueTask: vi.fn(), attachIssueTask: vi.fn(), unlinkIssueTask: vi.fn() }
}));

import { ApiError, type TrackerChoice, type TrackerLink } from "@/api";
import { api } from "@/apiClient";

import { IssueTasks } from "./IssueTasks";

const getTasks = vi.mocked(api.getIssueTasks);
const createTask = vi.mocked(api.createIssueTask);
const attachTask = vi.mocked(api.attachIssueTask);
const unlinkTask = vi.mocked(api.unlinkIssueTask);

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const linear: TrackerChoice = { id: 7, name: "Linear", kind: "linear", icon: {}, scope: "project" };
const board: TrackerChoice = { id: 8, name: "Shared board", kind: "http", icon: { name: "flag", color: "#7c3aed" }, scope: "instance" };
const linked: TrackerLink = {
  id: 1,
  integration_id: 7,
  integration_name: "Linear",
  kind: "linear",
  icon: {},
  external_id: "ENG-12",
  external_url: "https://linear.app/acme/issue/ENG-12",
  state: "linked",
  stale: false,
  merged: false,
  created_at: "2026-12-01T00:00:00Z"
};
const interrupted: TrackerLink = { ...linked, external_id: "", external_url: "", state: "pending", stale: true };

function renderTasks() {
  render(
    <MemoryRouter>
      <IssueTasks issueId={42} slug="shop" />
    </MemoryRouter>
  );
}

describe("IssueTasks", () => {
  beforeEach(() => {
    sessionRole.current = "member";
    for (const mock of [getTasks, createTask, attachTask, unlinkTask, toasts.success, toasts.error, toasts.info]) {
      mock.mockReset();
    }
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("points an owner to the settings when there is nothing yet, and a member only to attaching", async () => {
    getTasks.mockResolvedValue({ links: [], integrations: [] });
    renderTasks();
    expect(await screen.findByRole("button", { name: "Attach task" })).toBeDefined();
    expect(screen.queryByRole("link", { name: "Set up an issue tracker" })).toBeNull();

    sessionRole.current = "owner";
    renderTasks();
    expect((await screen.findByRole("link", { name: "Set up an issue tracker" })).getAttribute("href")).toBe("/shop/settings/trackers");
  });

  it("creates a task in the only tracker with one click and stays busy meanwhile", async () => {
    getTasks.mockResolvedValueOnce({ links: [], integrations: [linear] });
    getTasks.mockResolvedValue({ links: [linked], integrations: [linear] });
    let finish: (link: TrackerLink) => void = () => {};
    createTask.mockReturnValue(new Promise((resolve) => (finish = resolve)));

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Create task in Linear" }));

    const busy = screen.getByRole<HTMLButtonElement>("button", { name: "Creating task in Linear…" });
    expect(busy.disabled).toBe(true);
    expect(busy.getAttribute("aria-busy")).toBe("true");
    expect(createTask).toHaveBeenCalledExactlyOnceWith(42, 7);

    await act(async () => finish(linked));

    const task = await screen.findByRole("link", { name: /ENG-12/ });
    expect(task.getAttribute("href")).toBe("https://linear.app/acme/issue/ENG-12");
    expect(task.getAttribute("target")).toBe("_blank");
    expect(task.getAttribute("rel")).toBe("noopener noreferrer");
    expect(toasts.success).toHaveBeenCalledWith("Created ENG-12 in Linear.");
    expect(screen.queryByRole("button", { name: /Creat/ })).toBeNull();
  });

  it("offers several trackers in a menu split by scope", async () => {
    getTasks.mockResolvedValue({ links: [], integrations: [linear, board] });
    createTask.mockResolvedValue({ ...linked, integration_id: 8 });

    renderTasks();
    fireEvent.keyDown(await screen.findByRole("button", { name: "Create task" }), { key: "Enter" });

    const own = within(screen.getByRole("group", { name: "This project's trackers" })).getAllByRole("menuitem");
    expect(own.map((item) => item.textContent)).toEqual(["Linear"]);
    fireEvent.click(within(screen.getByRole("group", { name: "Trackers for all projects" })).getByRole("menuitem", { name: "Shared board" }));

    await waitFor(() => expect(createTask).toHaveBeenCalledWith(42, 8));
  });

  it("shows the task a conflict names", async () => {
    getTasks.mockResolvedValueOnce({ links: [], integrations: [linear] });
    getTasks.mockResolvedValue({ links: [linked], integrations: [linear] });
    createTask.mockRejectedValue(new ApiError(409, "the issue already has this task", null, { link: linked }));

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Create task in Linear" }));

    expect(await screen.findByRole("link", { name: /ENG-12/ })).toBeDefined();
    expect(toasts.info).toHaveBeenCalledWith("This issue already has ENG-12 in Linear.");
    expect(toasts.error).not.toHaveBeenCalled();
  });

  it("offers attaching beside a retry when the task may exist", async () => {
    getTasks.mockResolvedValue({ links: [], integrations: [linear] });
    createTask.mockRejectedValue(new ApiError(502, "linear: HTTP 500", null, { reply: "upstream broke", may_exist: true }));
    attachTask.mockResolvedValue(linked);

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Create task in Linear" }));

    const dialog = await screen.findByRole("dialog", { name: "The task may already exist" });
    expect(within(dialog).getByText("linear: HTTP 500")).toBeDefined();
    expect(within(dialog).getByText("upstream broke")).toBeDefined();
    expect(within(dialog).getByRole("button", { name: "Create again" })).toBeDefined();
    fireEvent.change(within(dialog).getByLabelText("Task URL"), { target: { value: " https://linear.app/acme/issue/ENG-12 " } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Attach" }));

    await waitFor(() => expect(attachTask).toHaveBeenCalledWith(42, "https://linear.app/acme/issue/ENG-12", 7));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("explains a refusal without suggesting the task exists, and retries", async () => {
    getTasks.mockResolvedValue({ links: [], integrations: [linear] });
    createTask.mockRejectedValueOnce(new ApiError(502, "linear: HTTP 401", null, { reply: "", may_exist: false }));
    createTask.mockResolvedValueOnce(linked);

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Create task in Linear" }));
    const dialog = await screen.findByRole("dialog", { name: "The task was not created" });
    expect(within(dialog).queryByLabelText("Task URL")).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Try again" }));

    await waitFor(() => expect(createTask).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("settles an interrupted creation by attaching, and removes what the server kept", async () => {
    getTasks.mockResolvedValue({ links: [{ ...interrupted, integration_id: null, integration_name: "" }], integrations: [] });
    attachTask.mockResolvedValue({ ...linked, id: 2 });
    unlinkTask.mockResolvedValue(undefined);

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: /was interrupted/ }));
    const dialog = await screen.findByRole("dialog", { name: "The task may already exist" });
    expect(within(dialog).queryByRole("button", { name: "Create again" })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("Task URL"), { target: { value: "https://linear.app/acme/issue/ENG-12" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Attach" }));

    await waitFor(() => expect(attachTask).toHaveBeenCalledWith(42, "https://linear.app/acme/issue/ENG-12", null));
    await waitFor(() => expect(unlinkTask).toHaveBeenCalledWith(42, 1));
  });

  it("removes or recreates an interrupted creation", async () => {
    getTasks.mockResolvedValue({ links: [interrupted], integrations: [linear] });
    unlinkTask.mockResolvedValue(undefined);
    createTask.mockRejectedValue(new ApiError(404, "tracker integration not found"));

    renderTasks();
    expect(await screen.findByRole("button", { name: /was interrupted/ })).toBeDefined();
    expect(screen.queryByRole("button", { name: "Create task in Linear" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /was interrupted/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove notice" }));
    await waitFor(() => expect(unlinkTask).toHaveBeenCalledWith(42, 1));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    fireEvent.click(screen.getByRole("button", { name: /was interrupted/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Create again" }));
    await waitFor(() => expect(toasts.error).toHaveBeenCalledWith("Task in Linear: tracker integration not found"));
    expect(createTask).toHaveBeenCalledWith(42, 7);
  });

  it("follows a creation running elsewhere until it is linked", async () => {
    vi.useFakeTimers();
    getTasks.mockResolvedValueOnce({ links: [{ ...interrupted, stale: false }], integrations: [linear] });
    getTasks.mockResolvedValue({ links: [linked], integrations: [linear] });

    renderTasks();
    await act(async () => {});
    expect(screen.getByRole("status").textContent).toBe("Creating task in Linear…");

    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(screen.getByRole("link", { name: /ENG-12/ })).toBeDefined();
    await act(() => vi.advanceTimersByTimeAsync(20000));
    expect(getTasks).toHaveBeenCalledTimes(2);
  });

  it("unlinks only after a confirmation that says the task stays", async () => {
    getTasks.mockResolvedValueOnce({ links: [linked], integrations: [linear] });
    getTasks.mockResolvedValue({ links: [], integrations: [linear] });
    unlinkTask.mockResolvedValue(undefined);

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Unlink ENG-12" }));
    const dialog = await screen.findByRole("dialog", { name: "Unlink this task?" });
    expect(dialog.textContent).toContain("stays in Linear");
    expect(unlinkTask).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Unlink task" }));

    await waitFor(() => expect(unlinkTask).toHaveBeenCalledWith(42, 1));
    expect(await screen.findByRole("button", { name: "Create task in Linear" })).toBeDefined();
  });

  it("attaches a task by URL, naming its tracker, and refuses another scheme", async () => {
    getTasks.mockResolvedValue({ links: [], integrations: [linear] });
    attachTask.mockRejectedValueOnce(new ApiError(404, "tracker integration not found"));
    attachTask.mockResolvedValueOnce(linked);

    renderTasks();
    fireEvent.click(await screen.findByRole("button", { name: "Attach task" }));
    const dialog = await screen.findByRole("dialog", { name: "Attach an existing task" });
    fireEvent.change(within(dialog).getByLabelText("Task URL"), { target: { value: "javascript:alert(1)" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Attach" }));
    expect(within(dialog).getByText("Enter the task's http:// or https:// URL.")).toBeDefined();
    expect(attachTask).not.toHaveBeenCalled();

    fireEvent.pointerDown(within(dialog).getByRole("combobox", { name: "Tracker" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(screen.getByRole("option", { name: "Linear" }));
    fireEvent.change(within(dialog).getByLabelText("Task URL"), { target: { value: "https://linear.app/acme/issue/ENG-12" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Attach" }));
    expect(await within(dialog).findByText("tracker integration not found")).toBeDefined();
    fireEvent.click(within(dialog).getByRole("button", { name: "Attach" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(attachTask).toHaveBeenLastCalledWith(42, "https://linear.app/acme/issue/ENG-12", 7);
  });

  it("shows a task without an openable URL as text", async () => {
    getTasks.mockResolvedValue({ links: [{ ...linked, external_url: "javascript:alert(1)" }], integrations: [] });
    renderTasks();
    expect(await screen.findByText("ENG-12")).toBeDefined();
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.queryByText(/opens in a new tab/)).toBeNull();
  });
});
