import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ renameSelf: vi.fn(), patchUser: vi.fn(), listUsers: vi.fn() }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: "owner" } },
    renameSelf: mocks.renameSelf
  })
}));
vi.mock("@/api", async (original) => ({
  ...(await original<typeof import("@/api")>()),
  fetchAuthProviders: vi.fn().mockResolvedValue({ sso: null })
}));
vi.mock("@/apiClient", () => ({
  api: {
    listUsers: mocks.listUsers,
    patchUser: mocks.patchUser,
    listInvites: vi.fn().mockResolvedValue([]),
    listGroups: vi.fn().mockResolvedValue([])
  }
}));

import { UsersPage } from "./UsersPage";

const base = { kind: "human", deactivated_at: null, created_at: "2026-09-01T00:00:00Z", mfa_enabled: false };

async function rename(email: string, name: string) {
  render(
    <MemoryRouter>
      <UsersPage />
    </MemoryRouter>
  );
  fireEvent.click(await screen.findByRole("button", { name: `Rename ${email}` }));
  fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: name } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
}

describe("UsersPage rename", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.listUsers.mockResolvedValue([
      { ...base, id: 1, name: "Ada", email: "ada@example.com", role: "owner" },
      { ...base, id: 2, name: "Bob", email: "bob@example.com", role: "member" }
    ]);
  });

  it("renames another user and reloads the list", async () => {
    await rename("bob@example.com", "Robert");

    expect(mocks.patchUser).toHaveBeenCalledWith(2, { name: "Robert" });
    expect(mocks.renameSelf).not.toHaveBeenCalled();
    expect(mocks.listUsers).toHaveBeenCalledTimes(2);
  });

  it("renames the owner through the session, so the menu shows the new name", async () => {
    await rename("ada@example.com", "Ada L");

    expect(mocks.renameSelf).toHaveBeenCalledWith("Ada L");
    expect(mocks.patchUser).not.toHaveBeenCalled();
  });
});
