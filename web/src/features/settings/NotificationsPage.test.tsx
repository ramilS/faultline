import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const toasts = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [{ id: 1, slug: "acme", name: "Acme" }] }, reload: vi.fn() })
}));

vi.mock("sonner", () => ({ toast: toasts }));

vi.mock("@/apiClient", () => ({
  api: {
    listNotificationChannels: vi.fn(),
    createNotificationChannel: vi.fn(),
    updateNotificationChannel: vi.fn(),
    deleteNotificationChannel: vi.fn(),
    testNotificationChannel: vi.fn(),
    listNotificationAttempts: vi.fn(),
    getNotificationMuteRules: vi.fn(),
    updateNotificationMuteRules: vi.fn(),
    listProjects: vi.fn()
  }
}));

import { ApiError, type NotificationChannel } from "@/api";
import { api } from "@/apiClient";

import { InstanceNotificationsPage, NotificationsPage } from "./NotificationsPage";

const listChannels = vi.mocked(api.listNotificationChannels);
const createChannel = vi.mocked(api.createNotificationChannel);
const updateChannel = vi.mocked(api.updateNotificationChannel);
const deleteChannel = vi.mocked(api.deleteNotificationChannel);
const testChannel = vi.mocked(api.testNotificationChannel);
const listAttempts = vi.mocked(api.listNotificationAttempts);
const getMuteRules = vi.mocked(api.getNotificationMuteRules);
const updateMuteRules = vi.mocked(api.updateNotificationMuteRules);
const listProjects = vi.mocked(api.listProjects);

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const telegram: NotificationChannel = {
  id: 3,
  name: "Backend on-call",
  kind: "telegram",
  target: "-1001234567890",
  has_secret: true,
  proxy: null,
  body_template: "",
  header_names: [],
  settings: {},
  enabled: true,
  notify_new: true,
  notify_regression: true,
  notify_resolved: false,
  notify_ignored: false,
  notify_unresolved: false,
  notify_release: false,
  notify_spike: false,
  threshold: null,
  environments: ["production"],
  min_level: "error",
  telegram_buttons: false,
  mute_rules: [],
  tag_filters: [],
  all_projects: false,
  projects: [],
  last_success_at: "2026-10-15T08:00:00Z",
  last_error: "telegram: HTTP 403: Forbidden: bot was kicked from the group chat",
  last_error_at: "2026-10-15T09:00:00Z",
  created_at: "2026-10-01T08:00:00Z"
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/shop/settings/notifications"]}>
      <Routes>
        <Route path="/:slug/settings/notifications" element={<NotificationsPage />} />
      </Routes>
    </MemoryRouter>
  );
}

function chooseOption(comboboxName: string, option: string) {
  fireEvent.pointerDown(screen.getByRole("combobox", { name: comboboxName }), { button: 0, ctrlKey: false, pointerType: "mouse" });
  fireEvent.click(screen.getByRole("option", { name: option }));
}

describe("NotificationsPage", () => {
  beforeEach(() => {
    for (const mock of [listChannels, createChannel, updateChannel, deleteChannel, testChannel, listAttempts, getMuteRules, updateMuteRules, toasts.success, toasts.error]) {
      mock.mockReset();
    }
    getMuteRules.mockResolvedValue([]);
  });

  it("lists channels with their filters and a failing delivery's reason", async () => {
    listChannels.mockResolvedValue([telegram, { ...telegram, id: 4, name: "Acme only", last_error: null, last_error_at: null, tag_filters: [{ key: "customer", value: "acme" }] }]);

    renderPage();

    expect(await screen.findByText("Backend on-call")).toBeDefined();
    const [, everyone, acme] = screen.getAllByRole("row");
    for (const filter of ["New issues and regressions", "error and above", "production"]) {
      expect(within(everyone).getByText(filter)).toBeDefined();
    }
    expect(within(everyone).queryByText("customer=acme")).toBeNull();
    expect(within(acme).getByText("customer=acme")).toBeDefined();
    expect(screen.getByText(/bot was kicked from the group chat/)).toBeDefined();
    expect(listChannels).toHaveBeenCalledWith("shop");
  });

  it("saves the project's mute rules and shows the server's refusal", async () => {
    listChannels.mockResolvedValue([telegram]);
    getMuteRules.mockResolvedValue([{ field: "culprit", pattern: "^vendor/" }]);
    updateMuteRules.mockRejectedValueOnce(new ApiError(400, "mute pattern \"(\" is not a valid regular expression"));
    updateMuteRules.mockResolvedValueOnce([{ field: "culprit", pattern: "^vendor/" }, { field: "title", pattern: "Timeout" }]);

    renderPage();
    expect(await screen.findByDisplayValue("^vendor/")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Add mute rule" }));
    fireEvent.change(screen.getByLabelText("Mute rule 2 pattern"), { target: { value: "(" } });
    fireEvent.click(screen.getByRole("button", { name: "Save mute rules" }));

    expect(await screen.findByText('mute pattern "(" is not a valid regular expression')).toBeDefined();
    expect(updateMuteRules).toHaveBeenCalledWith("shop", [
      { field: "culprit", pattern: "^vendor/" },
      { field: "title", pattern: "(" }
    ]);

    fireEvent.change(screen.getByLabelText("Mute rule 2 pattern"), { target: { value: " Timeout " } });
    fireEvent.click(screen.getByRole("button", { name: "Save mute rules" }));

    await waitFor(() => expect(toasts.success).toHaveBeenCalledWith("Mute rules saved."));
    expect(updateMuteRules).toHaveBeenLastCalledWith("shop", [
      { field: "culprit", pattern: "^vendor/" },
      { field: "title", pattern: "Timeout" }
    ]);
  });

  it("shows a channel's deliveries in a dialog, with the reply on demand", async () => {
    listChannels.mockResolvedValue([telegram]);
    listAttempts.mockResolvedValue([
      {
        id: 9,
        attempted_at: "2026-10-15T09:00:00Z",
        event: "issue.new",
        issue_id: 7,
        attempt: 2,
        status_code: 403,
        response_body: '{"ok":false,"description":"Forbidden: bot was kicked"}',
        error: "telegram: HTTP 403: Forbidden: bot was kicked",
        outcome: "abandoned"
      },
      { id: 8, attempted_at: "2026-10-15T08:00:00Z", event: "issue.test", issue_id: null, attempt: 1, status_code: 200, response_body: "", error: null, outcome: "sent" }
    ]);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Deliveries to Backend on-call" }));

    const dialog = await screen.findByRole("dialog", { name: "Deliveries to Backend on-call" });
    expect(await within(dialog).findByText("Gave up")).toBeDefined();
    expect(within(dialog).getByText("HTTP 403")).toBeDefined();
    expect(within(dialog).getByText("telegram: HTTP 403: Forbidden: bot was kicked")).toBeDefined();
    expect(within(dialog).getByText("Delivered")).toBeDefined();
    expect(within(dialog).getByText("issue.test")).toBeDefined();
    expect(within(dialog).getAllByText("Response body")).toHaveLength(1);
    expect(listAttempts).toHaveBeenCalledWith("shop", 3);
  });

  it("offers to add the first channel when there are none", async () => {
    listChannels.mockResolvedValue([]);

    renderPage();

    expect(await screen.findByText("No notification channels yet")).toBeDefined();
  });

  it("shows the channels for all projects that serve this one instead of claiming there are none", async () => {
    listChannels.mockImplementation(async (slug) =>
      slug === null
        ? [
            { ...telegram, id: 11, name: "Everyone", all_projects: true },
            { ...telegram, id: 12, name: "Shop team", projects: ["shop"] },
            { ...telegram, id: 13, name: "Billing team", projects: ["billing"] },
            { ...telegram, id: 14, name: "Switched off", all_projects: true, enabled: false }
          ]
        : []
    );
    listAttempts.mockResolvedValue([]);

    renderPage();

    const shared = await screen.findByRole("region", { name: "Also active here, set up in Notifications for all projects" });
    expect(within(shared).getByText("Everyone")).toBeDefined();
    expect(within(shared).getByText("Shop team")).toBeDefined();
    expect(screen.queryByText("Billing team")).toBeNull();
    expect(screen.queryByText("Switched off")).toBeNull();
    expect(screen.queryByText("No notification channels yet")).toBeNull();
    expect(within(shared).getByRole("link").getAttribute("href")).toBe("/settings/notifications");
    expect(within(shared).queryByRole("button", { name: "Edit Everyone" })).toBeNull();

    fireEvent.click(within(shared).getByRole("button", { name: "Deliveries to Everyone" }));
    await waitFor(() => expect(listAttempts).toHaveBeenCalledWith(null, 11));
  });

  it("creates a Telegram channel from the form", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockResolvedValue(telegram);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Backend on-call" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-1001234567890" } });
    fireEvent.change(screen.getByLabelText("Bot token"), { target: { value: "123456789:token" } });
    fireEvent.change(screen.getByLabelText("Environments"), { target: { value: "production, staging" } });
    fireEvent.click(screen.getByRole("button", { name: "Add tag filter" }));
    fireEvent.change(screen.getByLabelText("Tag filter 1 key"), { target: { value: "customer" } });
    fireEvent.change(screen.getByLabelText("Tag filter 1 value"), { target: { value: "acme-*" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "Regressions, when a resolved or ignored issue comes back" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Resolve and Ignore buttons under each message" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Resolved" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "New release" }));
    fireEvent.click(screen.getByRole("button", { name: "Add mute rule" }));
    chooseOption("Mute rule 1 field", "Exception type");
    fireEvent.change(screen.getByLabelText("Mute rule 1 pattern"), { target: { value: " ^ChunkLoadError$ " } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    await waitFor(() =>
      expect(createChannel).toHaveBeenCalledWith("shop", {
        name: "Backend on-call",
        kind: "telegram",
        target: "-1001234567890",
        secret: "123456789:token",
        enabled: true,
        notify_new: true,
        notify_regression: false,
        notify_resolved: true,
        notify_ignored: false,
        notify_unresolved: false,
        notify_release: true,
        notify_spike: true,
        threshold: null,
        environments: ["production", "staging"],
        min_level: "error",
        mute_rules: [{ field: "exception_type", pattern: "^ChunkLoadError$" }],
        tag_filters: [{ key: "customer", value: "acme-*" }],
        telegram_buttons: true
      })
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(listChannels.mock.calls.filter(([slug]) => slug === "shop")).toHaveLength(2);
  });

  it("creates a frequency-only channel and refuses a window longer than a day", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockResolvedValue({ ...telegram, notify_new: false, notify_regression: false, threshold: { count: 50, window_minutes: 5 } });

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Spikes" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-1001234567890" } });
    fireEvent.change(screen.getByLabelText("Bot token"), { target: { value: "123456789:token" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "New issues" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Regressions, when a resolved or ignored issue comes back" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Many events of one issue in a short time" }));
    fireEvent.change(screen.getByLabelText("Events"), { target: { value: "50" } });
    fireEvent.change(screen.getByLabelText("Within (minutes)"), { target: { value: "1441" } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    expect(await screen.findByText("Enter a window from 1 to 1440 minutes.")).toBeDefined();
    expect(createChannel).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText("Within (minutes)"), { target: { value: "5" } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    await waitFor(() =>
      expect(createChannel).toHaveBeenCalledWith(
        "shop",
        expect.objectContaining({ notify_new: false, notify_regression: false, threshold: { count: 50, window_minutes: 5 } })
      )
    );
  });

  it("creates a webhook channel with its own fields", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockResolvedValue({ ...telegram, kind: "webhook" });

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    chooseOption("Type", "Webhook");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Incident bot" } });
    fireEvent.change(screen.getByLabelText("URL"), { target: { value: "https://hooks.example/faultline" } });
    chooseOption("Minimum level", "warning");
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    await waitFor(() =>
      expect(createChannel).toHaveBeenCalledWith(
        "shop",
        expect.objectContaining({ kind: "webhook", target: "https://hooks.example/faultline", secret: "", min_level: "warning" })
      )
    );
  });

  it("stops a Telegram channel without a token before calling the server", async () => {
    listChannels.mockResolvedValue([]);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Ops" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-100" } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    expect(await screen.findByText("Enter the bot token from @BotFather.")).toBeDefined();
    expect(createChannel).not.toHaveBeenCalled();
  });

  it("shows the server's rejection inside the dialog", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockRejectedValue(new ApiError(400, "bot token must look like 123456789:AA... as issued by @BotFather", null));

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Ops" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-100" } });
    fireEvent.change(screen.getByLabelText("Bot token"), { target: { value: "nope" } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    const dialog = await screen.findByRole("dialog");
    expect(await within(dialog).findByText(/bot token must look like/)).toBeDefined();
  });

  it("saves an edit without resending the stored token", async () => {
    listChannels.mockResolvedValue([telegram]);
    updateChannel.mockResolvedValue(telegram);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Edit Backend on-call" }));
    expect(screen.getByRole("combobox", { name: "Type" }).hasAttribute("disabled")).toBe(true);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Backend" } });
    fireEvent.click(screen.getByRole("button", { name: "Save channel" }));

    await waitFor(() => expect(updateChannel).toHaveBeenCalledTimes(1));
    const [slug, id, input] = updateChannel.mock.calls[0];
    expect([slug, id, input.name]).toEqual(["shop", 3, "Backend"]);
    expect("secret" in input).toBe(false);
    expect("proxy" in input).toBe(false);
  });

  it("creates a Telegram channel behind a proxy", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockResolvedValue(telegram);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Ops" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-100" } });
    fireEvent.change(screen.getByLabelText("Bot token"), { target: { value: "123456789:token" } });
    fireEvent.change(screen.getByLabelText("Proxy (optional)"), { target: { value: "socks5://bot:pw@proxy.example.com:1080" } });
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    await waitFor(() =>
      expect(createChannel).toHaveBeenCalledWith("shop", expect.objectContaining({ proxy: "socks5://bot:pw@proxy.example.com:1080" }))
    );
  });

  it("shows the masked proxy and removes it on request", async () => {
    const proxied = { ...telegram, proxy: "socks5://bot:xxxxx@proxy.example.com:1080" };
    listChannels.mockResolvedValue([proxied]);
    updateChannel.mockResolvedValue({ ...proxied, proxy: null });

    renderPage();
    expect(await screen.findByText("via socks5://bot:xxxxx@proxy.example.com:1080")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Edit Backend on-call" }));
    expect(screen.getByText("Currently socks5://bot:xxxxx@proxy.example.com:1080. Leave blank to keep it.")).toBeDefined();
    fireEvent.click(screen.getByRole("checkbox", { name: "Remove the proxy and connect directly" }));
    fireEvent.click(screen.getByRole("button", { name: "Save channel" }));

    await waitFor(() => expect(updateChannel).toHaveBeenCalledTimes(1));
    expect(updateChannel.mock.calls[0][2].proxy).toBe("");
  });

  it("reports a successful test message", async () => {
    listChannels.mockResolvedValue([telegram]);
    testChannel.mockResolvedValue(undefined);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Send a test message to Backend on-call" }));

    await waitFor(() => expect(toasts.success).toHaveBeenCalledWith("Test message sent to Backend on-call."));
    expect(testChannel).toHaveBeenCalledWith("shop", 3);
  });

  it("reports why a test message failed", async () => {
    listChannels.mockResolvedValue([telegram]);
    testChannel.mockRejectedValue(new ApiError(502, "telegram: HTTP 400: Bad Request: chat not found", null));

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Send a test message to Backend on-call" }));

    await waitFor(() =>
      expect(toasts.error).toHaveBeenCalledWith("Test message to Backend on-call failed: telegram: HTTP 400: Bad Request: chat not found")
    );
  });

  it("deletes a channel after confirmation", async () => {
    let stored = [telegram];
    listChannels.mockImplementation(async (slug) => (slug === "shop" ? stored : []));
    deleteChannel.mockImplementation(async () => {
      stored = [];
    });

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Delete Backend on-call" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete channel" }));

    await waitFor(() => expect(deleteChannel).toHaveBeenCalledWith("shop", 3));
    expect(await screen.findByText("No notification channels yet")).toBeDefined();
  });
});

describe("InstanceNotificationsPage", () => {
  const renderInstancePage = () =>
    render(
      <MemoryRouter>
        <InstanceNotificationsPage />
      </MemoryRouter>
    );

  beforeEach(() => {
    for (const mock of [listChannels, createChannel, getMuteRules, listProjects]) {
      mock.mockReset();
    }
    listProjects.mockResolvedValue([
      { id: 1, slug: "shop", name: "Shop", platform: "javascript", source_link_template: "", source_stack_root: "", source_root: "", allowed_domains: [], event_rate_limit_per_minute: null, created_at: "2026-10-01T08:00:00Z" },
      { id: 2, slug: "billing", name: "Billing", platform: "go", source_link_template: "", source_stack_root: "", source_root: "", allowed_domains: [], event_rate_limit_per_minute: null, created_at: "2026-10-01T08:00:00Z" }
    ]);
  });

  it("lists the instance channels with the projects each serves, without project mute rules", async () => {
    listChannels.mockResolvedValue([
      { ...telegram, all_projects: true, last_error: null, last_error_at: null },
      { ...telegram, id: 4, name: "Billing only", projects: ["billing"], last_error: null, last_error_at: null }
    ]);

    renderInstancePage();

    expect(await screen.findByText("All projects")).toBeDefined();
    expect(screen.getByText("billing")).toBeDefined();
    expect(listChannels).toHaveBeenCalledWith(null);
    expect(getMuteRules).not.toHaveBeenCalled();
  });

  it("creates a channel for chosen projects and asks for one when none is chosen", async () => {
    listChannels.mockResolvedValue([]);
    createChannel.mockResolvedValue(telegram);

    renderInstancePage();
    fireEvent.click(await screen.findByRole("button", { name: "New channel" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Payments" } });
    fireEvent.change(screen.getByLabelText("Chat ID"), { target: { value: "-1001234567890" } });
    fireEvent.change(screen.getByLabelText("Bot token"), { target: { value: "123456789:token" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "All projects, including ones created later" }));
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    expect(await screen.findByText("Choose at least one project, or all of them.")).toBeDefined();
    expect(createChannel).not.toHaveBeenCalled();

    fireEvent.click(await screen.findByRole("checkbox", { name: "Billing" }));
    fireEvent.click(screen.getByRole("button", { name: "Add channel" }));

    await waitFor(() =>
      expect(createChannel).toHaveBeenCalledWith(null, expect.objectContaining({ name: "Payments", all_projects: false, projects: ["billing"] }))
    );
  });
});
