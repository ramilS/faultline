import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, name: "Ann", email: "ann@example.com", role: "member" } } })
}));

import { AccountPage } from "./AccountPage";

function open(address: string) {
  render(
    <MemoryRouter initialEntries={[address]}>
      <Routes>
        <Route path="/settings/account" element={<AccountPage />} />
        <Route path="/settings/assistants" element={<p>Assistants page</p>} />
      </Routes>
    </MemoryRouter>
  );
}

describe("AccountPage", () => {
  it.each(["ai", "api"])("sends the old %s tab to the assistants page", (tab) => {
    open(`/settings/account?tab=${tab}`);

    screen.getByText("Assistants page");
  });

  it("keeps the profile and has no assistants tab", () => {
    open("/settings/account");

    screen.getByText("ann@example.com");
    expect(screen.queryByRole("tab", { name: "AI assistants" })).toBeNull();
  });
});
