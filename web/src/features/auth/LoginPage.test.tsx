import { fireEvent, render, screen } from "@testing-library/react";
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
  api: { me: vi.fn().mockRejectedValue(new Error("not signed in")), login: vi.fn(), completeMfaLogin: vi.fn() },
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
  ])("names the single provider %s an older server reports on the button", async (provider, label) => {
    mockProviders({ sso: { enabled: true, provider } });
    renderLoginPage();

    const link = await screen.findByRole("link", { name: label });
    expect(link.getAttribute("href")).toBe(`/api/v1/auth/sso/start?provider=${provider}`);
  });

  it("offers one button per configured provider", async () => {
    mockProviders({
      sso: {
        enabled: true,
        provider: "google",
        providers: [
          { slug: "google", name: "Google" },
          { slug: "corp-okta", name: "Corp Okta" }
        ]
      }
    });
    renderLoginPage();

    expect((await screen.findByRole("link", { name: "Sign in with Google" })).getAttribute("href")).toBe("/api/v1/auth/sso/start?provider=google");
    expect(screen.getByRole("link", { name: "Sign in with Corp Okta" }).getAttribute("href")).toBe("/api/v1/auth/sso/start?provider=corp-okta");
  });

  it.each([
    ["/oauth/authorize?rid=abc", "/api/v1/auth/sso/start?provider=zitadel&next=%2Foauth%2Fauthorize%3Frid%3Dabc"],
    ["//evil.example", "/api/v1/auth/sso/start?provider=zitadel"]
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

  describe("when members sign in only with SSO", () => {
    beforeEach(() => {
      mockProviders({ sso: { enabled: true, provider: "google", required_for_members: true } });
    });

    it("leads with SSO and keeps the password form behind the owner link", async () => {
      renderLoginPage();

      expect(await screen.findByRole("link", { name: "Sign in with Google" })).toBeDefined();
      expect(screen.queryByLabelText("Password")).toBeNull();
      expect(screen.getByText(/Members sign in with Google/)).toBeDefined();

      fireEvent.click(screen.getByRole("button", { name: "Owner? Sign in with a password" }));
      expect(screen.getByLabelText("Password")).toBeDefined();
      expect(screen.getByRole("button", { name: /^sign in$/i })).toBeDefined();
    });

    it("keeps the password form first when members may still use passwords", async () => {
      mockProviders({ sso: { enabled: true, provider: "google" } });
      renderLoginPage();

      await screen.findByRole("link", { name: "Sign in with Google" });
      expect(screen.getByLabelText("Password")).toBeDefined();
      expect(screen.queryByRole("button", { name: "Owner? Sign in with a password" })).toBeNull();
    });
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

  describe("two-factor step", () => {
    const user = { id: 1, name: "Ann", email: "ann@example.com", role: "member" as const };

    function renderWithLanding() {
      render(
        <MemoryRouter initialEntries={["/login"]}>
          <SessionProvider>
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route path="/issues" element={<p>Issue stream</p>} />
            </Routes>
          </SessionProvider>
        </MemoryRouter>
      );
    }

    async function submitPassword() {
      fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "ann@example.com" } });
      fireEvent.change(screen.getByLabelText("Password"), { target: { value: "correct horse battery" } });
      fireEvent.click(screen.getByRole("button", { name: /^sign in$/i }));
    }

    function submitCode(code: string) {
      fireEvent.change(screen.getByLabelText("Authentication code"), { target: { value: code } });
      fireEvent.click(screen.getByRole("button", { name: "Verify" }));
    }

    beforeEach(() => {
      mockProviders({ sso: { enabled: false } });
      vi.mocked(api.login).mockReset();
      vi.mocked(api.completeMfaLogin).mockReset();
    });

    it("asks for a code after the password and signs in with it", async () => {
      vi.mocked(api.login).mockResolvedValue({ kind: "mfa_required" });
      vi.mocked(api.completeMfaLogin).mockResolvedValue(user);
      renderWithLanding();

      await submitPassword();
      await screen.findByLabelText("Authentication code");
      submitCode(" 123456 ");

      expect(await screen.findByText("Issue stream")).toBeDefined();
      expect(api.completeMfaLogin).toHaveBeenCalledWith("123456");
    });

    it("keeps the code step and explains a wrong code", async () => {
      vi.mocked(api.login).mockResolvedValue({ kind: "mfa_required" });
      vi.mocked(api.completeMfaLogin).mockRejectedValue(new ApiError(401, "invalid code"));
      renderWithLanding();

      await submitPassword();
      await screen.findByLabelText("Authentication code");
      submitCode("000000");

      expect((await screen.findByRole("alert")).textContent).toContain("That code is not valid");
      expect(screen.getByLabelText("Authentication code")).toBeDefined();
    });

    it("returns to the password step when the sign-in expired", async () => {
      vi.mocked(api.login).mockResolvedValue({ kind: "mfa_required" });
      vi.mocked(api.completeMfaLogin).mockRejectedValue(new ApiError(410, "sign-in expired"));
      renderWithLanding();

      await submitPassword();
      await screen.findByLabelText("Authentication code");
      submitCode("123456");

      expect((await screen.findByRole("alert")).textContent).toContain("Your sign-in expired");
      expect(screen.getByLabelText("Password")).toBeDefined();
    });

    it("switches to a recovery code", async () => {
      vi.mocked(api.login).mockResolvedValue({ kind: "mfa_required" });
      vi.mocked(api.completeMfaLogin).mockResolvedValue(user);
      renderWithLanding();

      await submitPassword();
      fireEvent.click(await screen.findByRole("button", { name: "Use a recovery code instead" }));
      fireEvent.change(screen.getByLabelText("Recovery code"), { target: { value: "abcde-fghij" } });
      fireEvent.click(screen.getByRole("button", { name: "Verify" }));

      expect(await screen.findByText("Issue stream")).toBeDefined();
      expect(api.completeMfaLogin).toHaveBeenCalledWith("abcde-fghij");
    });
  });
});
