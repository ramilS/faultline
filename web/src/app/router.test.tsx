import { render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: new Proxy({}, { get: () => vi.fn(() => new Promise<never>(() => undefined)) }),
  setUnauthorizedListener: vi.fn()
}));
vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: "owner" } },
    signOut: vi.fn()
  })
}));
vi.mock("@/features/theme/ThemeProvider", () => ({
  useTheme: () => ({ preference: "light", resolved: "light", setPreference: vi.fn() })
}));

import { AppRouter } from "./router";

function Address() {
  const { pathname, hash } = useLocation();
  return <output aria-label="Address">{pathname + hash}</output>;
}

describe("AppRouter", () => {
  it.each([
    ["/shop/settings/artifact-tokens", "/shop/settings/debug-files"],
    ["/shop/settings/artifacts", "/shop/settings/debug-files"],
    ["/shop/settings/inbound-filters", "/shop/settings/filters"],
    ["/shop/settings/keys#spike-protection", "/shop/settings/filters#spike-protection"]
  ])("leads the moved settings page %s to %s", (from, to) => {
    Element.prototype.scrollIntoView = vi.fn();
    window.scrollTo = vi.fn();
    render(
      <MemoryRouter initialEntries={[from]}>
        <Address />
        <AppRouter />
      </MemoryRouter>
    );

    expect(screen.getByRole("status", { name: "Address" }).textContent).toBe(to);
  });
});
