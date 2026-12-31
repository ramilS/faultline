import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: {
    getTelegramStatus: vi.fn(),
    listProjects: vi.fn(),
    createTelegramLinkCode: vi.fn(),
    unlinkTelegram: vi.fn(),
    setTelegramPreferences: vi.fn()
  }
}));

import type { Project, TelegramStatus } from "@/api";
import { api } from "@/apiClient";

import { TelegramSection } from "./TelegramSection";

const getTelegramStatus = vi.mocked(api.getTelegramStatus);
const listProjects = vi.mocked(api.listProjects);
const createTelegramLinkCode = vi.mocked(api.createTelegramLinkCode);
const setTelegramPreferences = vi.mocked(api.setTelegramPreferences);

const shop: Project = {
  id: 10,
  slug: "shop",
  name: "Shop",
  platform: "javascript",
  source_link_template: "",
  source_stack_root: "",
  source_root: "", allowed_domains: [], event_rate_limit_per_minute: null,
  created_at: "2026-12-01T00:00:00Z"
};

const unlinked: TelegramStatus = { available: true, bot_username: "fl_bot", link: null };
const linked: TelegramStatus = {
  ...unlinked,
  link: {
    telegram_user_id: 501,
    username: "ann",
    name: "Ann",
    linked_at: "2026-12-01T00:00:00Z",
    notify_assigned: true,
    projects: []
  }
};

afterEach(() => {
  vi.clearAllMocks();
});

describe("TelegramSection", () => {
  it.each([
    { reader: "the owner", isOwner: true, hinted: true },
    { reader: "a member", isOwner: false, hinted: false }
  ])("tells $reader that Telegram is not available", async ({ isOwner, hinted }) => {
    getTelegramStatus.mockResolvedValue({ ...unlinked, available: false, bot_username: null });
    listProjects.mockResolvedValue([]);
    render(<TelegramSection isOwner={isOwner} />);

    expect(await screen.findByText(/Not available on this server/)).toBeDefined();
    expect(screen.queryByText("FAULTLINE_TELEGRAM_BOT_TOKEN") !== null).toBe(hinted);
    expect(screen.queryByRole("button", { name: "Link Telegram" })).toBeNull();
  });

  it("offers Save only while something differs from what is saved", async () => {
    getTelegramStatus.mockResolvedValue(linked);
    listProjects.mockResolvedValue([shop]);
    render(<TelegramSection isOwner={false} />);

    const save = await screen.findByRole<HTMLButtonElement>("button", { name: "Save" });
    expect(save.disabled).toBe(true);
    fireEvent.click(screen.getByRole("checkbox", { name: "Shop" }));
    expect(save.disabled).toBe(false);
    fireEvent.click(screen.getByRole("checkbox", { name: "Shop" }));
    expect(save.disabled).toBe(true);
  });

  it("shortens a long project list but keeps the chosen ones in it", async () => {
    const projects = Array.from({ length: 12 }, (_, index) => ({ ...shop, id: index, slug: `p${index}`, name: `Project ${index}` }));
    getTelegramStatus.mockResolvedValue({ ...linked, link: { ...linked.link!, projects: ["p11"] } });
    listProjects.mockResolvedValue(projects);
    render(<TelegramSection isOwner={false} />);

    expect(await screen.findByRole("checkbox", { name: "Project 11" })).toBeDefined();
    expect(screen.queryByRole("checkbox", { name: "Project 10" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show all 12 projects" }));
    expect(screen.getByRole("checkbox", { name: "Project 10" })).toBeDefined();
  });

  it("issues a code and links to the bot with it", async () => {
    getTelegramStatus.mockResolvedValue(unlinked);
    listProjects.mockResolvedValue([shop]);
    createTelegramLinkCode.mockResolvedValue({
      code: "abc",
      deep_link: "https://t.me/fl_bot?start=abc",
      bot_username: "fl_bot",
      expires_at: "2099-01-01T00:00:00Z"
    });
    render(<TelegramSection isOwner={false} />);

    fireEvent.click(await screen.findByRole("button", { name: "Link Telegram" }));

    const link = await screen.findByRole("link", { name: "Open @fl_bot in Telegram" });
    expect(link.getAttribute("href")).toBe("https://t.me/fl_bot?start=abc");
  });

  it("shows the command to send when the bot's username is unknown", async () => {
    getTelegramStatus.mockResolvedValue({ ...unlinked, bot_username: null });
    listProjects.mockResolvedValue([]);
    createTelegramLinkCode.mockResolvedValue({ code: "abc", deep_link: null, bot_username: null, expires_at: "2099-01-01T00:00:00Z" });
    render(<TelegramSection isOwner={false} />);

    fireEvent.click(await screen.findByRole("button", { name: "Link Telegram" }));

    expect(await screen.findByText("/start abc")).toBeDefined();
  });

  it("saves the projects chosen for personal messages", async () => {
    getTelegramStatus.mockResolvedValue(linked);
    listProjects.mockResolvedValue([shop]);
    setTelegramPreferences.mockResolvedValue(linked);
    render(<TelegramSection isOwner={false} />);

    expect(await screen.findByText("@ann")).toBeDefined();
    fireEvent.click(screen.getByRole("checkbox", { name: "When an issue is assigned to me" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Shop" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(setTelegramPreferences).toHaveBeenCalledWith({ notify_assigned: false, projects: ["shop"] }));
  });

  it("keeps a link but hides personal messages once the instance bot is gone", async () => {
    getTelegramStatus.mockResolvedValue({ ...linked, available: false });
    listProjects.mockResolvedValue([shop]);
    render(<TelegramSection isOwner={false} />);

    expect(await screen.findByRole("button", { name: "Unlink" })).toBeDefined();
    expect(screen.queryByText("Personal messages")).toBeNull();
  });
});
