import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

// LoginPage's failureMessage() branches on `caught instanceof ApiError` to
// produce the 401/429 copy, so this must preserve the real ApiError rather
// than replace the whole module — a bare vi.mock("@/api") would break that
// `instanceof` check silently.
vi.mock("@/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api")>()),
  fetchAuthProviders: vi.fn()
}));

// SessionProvider probes `/auth/me` on mount through the shared apiClient.
// Mocking it here is the smallest way to render a real SessionProvider
// (LoginPage needs the real one, not a stubbed useSession, since it also
// reads `session.state` to redirect an already-authenticated visitor) without
// making a real network call in jsdom.
vi.mock("@/apiClient", () => ({
  api: { me: vi.fn().mockRejectedValue(new Error("not signed in")) },
  setUnauthorizedListener: vi.fn()
}));

// LoginPage renders ThemeToggle unconditionally, which needs a ThemeProvider
// that in turn calls `window.matchMedia` — jsdom does not implement it. The
// toggle is not under test here, so it is stubbed out rather than standing up
// a ThemeProvider (and a matchMedia polyfill) just to satisfy it.
vi.mock("@/features/theme/ThemeToggle", () => ({
  ThemeToggle: () => null
}));

import { ApiError, fetchAuthProviders, type AuthProviders } from "@/api";
import { api } from "@/apiClient";
import { SessionProvider } from "@/features/auth/SessionProvider";

import { LoginPage } from "./LoginPage";

const mockedFetchAuthProviders = vi.mocked(fetchAuthProviders);

function renderLoginPage(entry = "/login") {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <SessionProvider>
        <LoginPage />
      </SessionProvider>
    </MemoryRouter>
  );
}

function mockProviders(value: AuthProviders) {
  mockedFetchAuthProviders.mockResolvedValue(value);
}

function mockProvidersFailure() {
  mockedFetchAuthProviders.mockRejectedValue(new ApiError(500, "boom"));
}

describe("LoginPage", () => {
  beforeEach(() => {
    mockedFetchAuthProviders.mockReset();
  });

  it.each([
    ["google", "Sign in with Google"],
    ["zitadel", "Sign in with Zitadel"],
    ["okta", "Sign in with SSO"],
    [undefined, "Sign in with SSO"],
  ])("names the configured SSO provider %s on the button", async (provider, label) => {
    mockProviders({ sso: { enabled: true, provider } });
    renderLoginPage();

    const link = await screen.findByRole("link", { name: label });
    expect(link.getAttribute("href")).toBe("/api/v1/auth/sso/start");
  });

  it.each([
    ["/oauth/authorize?rid=abc", "/api/v1/auth/sso/start?next=%2Foauth%2Fauthorize%3Frid%3Dabc"],
    ["//evil.example", "/api/v1/auth/sso/start"]
  ])("carries a safe next path %s through SSO", async (next, href) => {
    mockProviders({ sso: { enabled: true, provider: "zitadel" } });
    renderLoginPage(`/login?next=${encodeURIComponent(next)}`);

    const link = await screen.findByRole("link", { name: "Sign in with Zitadel" });
    expect(link.getAttribute("href")).toBe(href);
  });

  it.each([
    ["zitadel", 2],
    ["google", 0],
  ])("shows the Zitadel logo on the %s button only for Zitadel", async (provider, logos) => {
    mockProviders({ sso: { enabled: true, provider } });
    renderLoginPage();

    const link = await screen.findByRole("link", { name: /sign in with/i });
    const sources = Array.from(link.querySelectorAll("img"), (image) => image.getAttribute("src"));
    expect(sources).toHaveLength(logos);
    expect(sources.every((source) => source?.includes("zitadel-logo"))).toBe(true);
  });

  it("shows no SSO control when the deployment has none", async () => {
    mockProviders({ sso: { enabled: false } });
    renderLoginPage();

    await screen.findByLabelText(/email/i);
    expect(screen.queryByRole("link", { name: /sign in with google/i })).toBeNull();
  });

  // A 200 whose body is missing `sso` is not hypothetical: the endpoint is
  // unauthenticated, so a proxy or a future response shape can produce one.
  // The effect's .catch() cannot help here — the request succeeded — so a
  // read of `providers.sso.enabled` throws during render and takes the
  // password form down with it, which is the opposite of what the swallowed
  // rejection above is for.
  it("keeps the password form when the providers response omits sso", async () => {
    mockedFetchAuthProviders.mockResolvedValue({} as AuthProviders);
    renderLoginPage();

    await screen.findByLabelText(/email/i);
    expect(screen.queryByRole("link", { name: /sign in with google/i })).toBeNull();
    expect(screen.getByRole("button", { name: /^sign in$/i })).not.toBeNull();
  });

  it("shows no SSO control when the providers request fails", async () => {
    mockProvidersFailure();
    renderLoginPage();

    await screen.findByLabelText(/email/i);
    expect(screen.queryByRole("link", { name: /sign in with google/i })).toBeNull();
  });

  it("sends a signed-in visitor with no next path to the issue stream", async () => {
    mockProviders({ sso: { enabled: false } });
    vi.mocked(api.me).mockResolvedValueOnce({ id: 1, name: "Ann", email: "ann@example.com", role: "member" });

    render(
      <MemoryRouter initialEntries={["/login"]}>
        <SessionProvider>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/issues" element={<p>Issue stream</p>} />
            <Route path="/projects" element={<p>Projects</p>} />
          </Routes>
        </SessionProvider>
      </MemoryRouter>
    );

    expect(await screen.findByText("Issue stream")).toBeDefined();
  });
});
