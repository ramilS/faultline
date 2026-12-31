import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

const signOut = vi.fn();

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada Lovelace", role: "member", email: "ada@example.com" } },
    signOut
  })
}));

vi.mock("@/features/theme/ThemeProvider", () => ({
  useTheme: () => ({ preference: "light", resolved: "light", setPreference: vi.fn() })
}));

import { UserMenu } from "./UserMenu";

function renderMenu() {
  render(
    <MemoryRouter initialEntries={["/issues"]}>
      <UserMenu />
      <Routes>
        <Route path="/issues" element={<p>Issue stream</p>} />
        <Route path="/settings/account" element={<p>Account screen</p>} />
      </Routes>
    </MemoryRouter>
  );
  fireEvent.pointerDown(screen.getByRole("button", { name: /Ada Lovelace/ }), {
    button: 0,
    ctrlKey: false,
    pointerType: "mouse"
  });
}

describe("UserMenu", () => {
  it("opens the account screen", () => {
    renderMenu();

    fireEvent.click(screen.getByRole("menuitem", { name: "My account" }));

    expect(screen.getByText("Account screen")).toBeDefined();
  });

  it("signs the user out", () => {
    renderMenu();

    fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));

    expect(signOut).toHaveBeenCalledOnce();
  });
});
