import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ role: "member", renameSelf: vi.fn(), listOwnGroups: vi.fn() }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ann", email: "ann@example.com", role: mocks.role } },
    renameSelf: mocks.renameSelf
  })
}));
vi.mock("@/features/theme/ThemeProvider", () => ({
  useTheme: () => ({ preference: "light", resolved: "light", setPreference: vi.fn() })
}));
vi.mock("@/apiClient", () => ({ api: { listOwnGroups: mocks.listOwnGroups } }));
vi.mock("@/features/account/SignInSection", () => ({ SignInSection: () => null }));
vi.mock("@/features/account/SessionsSection", () => ({ SessionsSection: () => null }));
vi.mock("@/features/account/TelegramSection", () => ({ TelegramSection: () => null }));

import { AccountPage } from "./AccountPage";

function Hash() {
  return <output aria-label="Hash">{useLocation().hash}</output>;
}

function open(address: string) {
  render(
    <MemoryRouter initialEntries={[address]}>
      <Hash />
      <Routes>
        <Route path="/settings/account" element={<AccountPage />} />
        <Route path="/settings/assistants" element={<p>Assistants page</p>} />
      </Routes>
    </MemoryRouter>
  );
}

describe("AccountPage", () => {
  beforeEach(() => {
    mocks.role = "member";
    mocks.renameSelf.mockReset().mockResolvedValue(undefined);
    mocks.listOwnGroups.mockReset().mockResolvedValue([]);
    Element.prototype.scrollIntoView = vi.fn();
  });

  it("sends an old assistants tab to the assistants page", () => {
    open("/settings/account?tab=ai");

    screen.getByText("Assistants page");
  });

  it("scrolls an old security tab to its section", () => {
    open("/settings/account?tab=security");

    expect(screen.getByRole("status", { name: "Hash" }).textContent).toBe("#sign-in");
    expect(Element.prototype.scrollIntoView).toHaveBeenCalled();
  });

  it("changes the name", async () => {
    open("/settings/account");
    fireEvent.click(screen.getByRole("button", { name: "Change name" }));
    const save = screen.getByRole<HTMLButtonElement>("button", { name: "Save" });
    expect(save.disabled).toBe(true);
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: "  Ann Lee " } });
    fireEvent.click(save);

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(mocks.renameSelf).toHaveBeenCalledWith("Ann Lee");
  });

  it("keeps the dialog open with the reason when the name is refused", async () => {
    mocks.renameSelf.mockRejectedValue(new Error("refused"));
    open("/settings/account");
    fireEvent.click(screen.getByRole("button", { name: "Change name" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: "Bob" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toBeDefined();
    screen.getByRole("dialog");
  });

  it("names the groups a member sees projects through", async () => {
    mocks.listOwnGroups.mockResolvedValue(["backend"]);
    open("/settings/account");

    expect((await screen.findByRole("list", { name: "Your groups" })).textContent).toBe("backend");
  });

  it("tells a member without groups why they see no projects", async () => {
    open("/settings/account");

    await screen.findByText(/You are not in any group/);
  });

  it("tells the owner about every project instead of groups", () => {
    mocks.role = "owner";
    open("/settings/account");

    screen.getByText(/You see every project/);
    expect(mocks.listOwnGroups).not.toHaveBeenCalled();
  });
});
