import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: {
    listSsoProviders: vi.fn(),
    createSsoProvider: vi.fn(),
    updateSsoProvider: vi.fn(),
    deleteSsoProvider: vi.fn()
  }
}));

import { ApiError, type SsoProvider } from "@/api";
import { api } from "@/apiClient";

import { SsoProvidersPage } from "./SsoProvidersPage";

const listProviders = vi.mocked(api.listSsoProviders);
const createProvider = vi.mocked(api.createSsoProvider);
const updateProvider = vi.mocked(api.updateSsoProvider);
const deleteProvider = vi.mocked(api.deleteSsoProvider);

const callbackURL = "https://faultline.example/api/v1/auth/sso/callback";

const corp: SsoProvider = {
  slug: "corp",
  name: "Corp Okta",
  issuer: "https://corp.okta.com",
  client_id: "client",
  client_secret_set: true,
  scopes: ["groups"],
  use_userinfo: false,
  claims: { email: "", email_verified: "", name: "", domain: "", groups: "" },
  allowed_domains: [],
  allowed_groups: ["engineering"],
  link_by_email: false,
  source: "api",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z"
};

const google: SsoProvider = { ...corp, slug: "google", name: "Google", issuer: "https://accounts.google.com", allowed_domains: ["example.com"], allowed_groups: [], source: "environment", created_at: null, updated_at: null };

function renderPage() {
  render(
    <MemoryRouter>
      <SsoProvidersPage />
    </MemoryRouter>
  );
}

describe("SsoProvidersPage", () => {
  beforeEach(() => {
    listProviders.mockReset();
    createProvider.mockReset();
    updateProvider.mockReset();
    deleteProvider.mockReset();
  });

  it("lists providers, and only the API's can be edited", async () => {
    listProviders.mockResolvedValue({ callback_url: callbackURL, providers: [google, corp] });
    renderPage();

    const googleRow = (await screen.findByText("Google")).closest("li");
    const corpRow = screen.getByText("Corp Okta").closest("li");
    if (googleRow === null || corpRow === null) {
      throw new Error("provider rows not rendered");
    }
    expect(within(googleRow).getByText("Environment")).toBeTruthy();
    expect(within(googleRow).queryByRole("button", { name: "Edit" })).toBeNull();
    expect(within(corpRow).getByRole("button", { name: "Edit" })).toBeTruthy();
    expect(within(corpRow).getByText("Allows groups engineering.")).toBeTruthy();
    expect(screen.getByText(callbackURL)).toBeTruthy();
  });

  it("adds a Google Workspace provider from the preset", async () => {
    listProviders.mockResolvedValue({ callback_url: callbackURL, providers: [] });
    createProvider.mockResolvedValue(corp);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Add the first provider" }));
    fireEvent.click(screen.getByRole("button", { name: "Google Workspace" }));
    fireEvent.change(screen.getByLabelText("Client id"), { target: { value: "google-client" } });
    fireEvent.change(screen.getByLabelText("Client secret"), { target: { value: "google-secret" } });
    fireEvent.change(screen.getByLabelText("Allowed domains"), { target: { value: "example.com" } });
    fireEvent.click(screen.getByRole("button", { name: "Add provider" }));

    await waitFor(() => expect(createProvider).toHaveBeenCalledTimes(1));
    expect(createProvider.mock.calls[0][0]).toMatchObject({
      slug: "google",
      issuer: "https://accounts.google.com",
      client_id: "google-client",
      client_secret: "google-secret",
      claims: { domain: "hd" },
      allowed_domains: ["example.com"],
      link_by_email: false
    });
    await waitFor(() => expect(listProviders).toHaveBeenCalledTimes(2));
  });

  it("refuses a provider without an allowlist before calling the server", async () => {
    listProviders.mockResolvedValue({ callback_url: callbackURL, providers: [] });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Add the first provider" }));
    fireEvent.change(screen.getByLabelText("Button name"), { target: { value: "Corp" } });
    fireEvent.change(screen.getByLabelText("Slug"), { target: { value: "corp" } });
    fireEvent.change(screen.getByLabelText("Issuer URL"), { target: { value: "https://idp.corp.example" } });
    fireEvent.change(screen.getByLabelText("Client id"), { target: { value: "client" } });
    fireEvent.change(screen.getByLabelText("Client secret"), { target: { value: "secret" } });
    fireEvent.click(screen.getByRole("button", { name: "Add provider" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Allow at least one domain or group");
    expect(createProvider).not.toHaveBeenCalled();
  });

  it("shows the server's refusal when the issuer does not answer discovery", async () => {
    listProviders.mockResolvedValue({ callback_url: callbackURL, providers: [corp] });
    updateProvider.mockRejectedValue(new ApiError(422, "the issuer did not answer OpenID Connect discovery"));
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect((screen.getByLabelText("Client secret") as HTMLInputElement).value).toBe("");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toContain("did not answer OpenID Connect discovery");
    expect(updateProvider).toHaveBeenCalledWith("corp", expect.objectContaining({ client_secret: "", allowed_groups: ["engineering"] }));
  });

  it("explains why providers cannot be added without a callback URL", async () => {
    listProviders.mockResolvedValue({ callback_url: "", providers: [] });
    renderPage();

    expect(await screen.findByText(/to add providers/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Add provider" }) as HTMLButtonElement).disabled).toBe(true);
  });
});
