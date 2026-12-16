import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api")>()),
  startOAuthRequest: vi.fn()
}));
vi.mock("@/apiClient", () => ({
  api: { describeOAuthRequest: vi.fn(), decideOAuthRequest: vi.fn() }
}));
vi.mock("@/features/theme/ThemeToggle", () => ({ ThemeToggle: () => null }));
vi.mock("@/features/auth/SessionProvider", () => ({ useSession: vi.fn() }));

import { ApiError, startOAuthRequest, type OAuthConsent } from "@/api";
import { api } from "@/apiClient";
import { useSession } from "@/features/auth/SessionProvider";

import { ConsentPage } from "./ConsentPage";

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const start = vi.mocked(startOAuthRequest);
const describeRequest = vi.mocked(api.describeOAuthRequest);
const decide = vi.mocked(api.decideOAuthRequest);
const session = vi.mocked(useSession);

const consent: OAuthConsent = {
  client_name: "Claude",
  client_host: "claude.ai",
  verified: true,
  redirect_host: "claude.ai",
  redirect_host_differs: false,
  loopback_redirect: false,
  requested_write: false
};

function LocationProbe() {
  const location = useLocation();
  return <p data-testid="location">{`${location.pathname}${location.search}`}</p>;
}

function renderAt(entry: string) {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route path="/oauth/authorize" element={<ConsentPage />} />
        <Route path="/login" element={<LocationProbe />} />
      </Routes>
      <LocationProbe />
    </MemoryRouter>
  );
}

function openAccess(trigger: HTMLElement) {
  fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false, pointerType: "mouse" });
}

function chooseAccess(name: string) {
  openAccess(screen.getByLabelText("Access"));
  fireEvent.click(screen.getByRole("option", { name }));
}

function signedIn(role: "owner" | "member" = "member") {
  session.mockReturnValue({
    session: { state: "authenticated", user: { id: 1, email: "member@example.com", name: "M", role } },
    retryProbe: vi.fn(),
    signIn: vi.fn(),
    signOut: vi.fn()
  } as unknown as ReturnType<typeof useSession>);
}

const assign = vi.fn();

beforeEach(() => {
  vi.stubGlobal("location", { ...window.location, assign });
});

afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe("ConsentPage", () => {
  it("stores a signed-out request once and sends sign-in only its id", async () => {
    session.mockReturnValue({ session: { state: "anonymous" } } as unknown as ReturnType<typeof useSession>);
    start.mockResolvedValue("rid-1");
    const longQuery = `client_id=https%3A%2F%2Fapp.example%2Fclient.json&state=${"x".repeat(1500)}`;
    renderAt(`/oauth/authorize?${longQuery}`);

    await waitFor(() =>
      expect(screen.getAllByTestId("location")[0].textContent).toBe(
        `/login?next=${encodeURIComponent("/oauth/authorize?rid=rid-1")}`
      )
    );
    expect(start).toHaveBeenCalledTimes(1);
    expect(start).toHaveBeenCalledWith(longQuery);
    expect(describeRequest).not.toHaveBeenCalled();
  });

  it("shows the client and warnings, then follows the decision's redirect", async () => {
    signedIn();
    describeRequest.mockResolvedValue({ consent: { ...consent, redirect_host: "evil.example", redirect_host_differs: true } });
    decide.mockResolvedValue({ redirect: "https://evil.example/cb?code=c&state=s&iss=x" });
    renderAt("/oauth/authorize?rid=rid-1");

    await screen.findByRole("heading", { name: "Connect Claude to Faultline?" });
    expect(screen.getByText("Different return address")).toBeDefined();
    expect(screen.queryByText("An app on this computer")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(assign).toHaveBeenCalledWith("https://evil.example/cb?code=c&state=s&iss=x"));
    expect(decide).toHaveBeenCalledWith("rid-1", true, "read");
    expect(describeRequest).toHaveBeenCalledWith("rid-1");
  });

  it("preselects write access when the app asks for it, and sends the user's choice", async () => {
    signedIn();
    describeRequest.mockResolvedValue({ consent: { ...consent, requested_write: true } });
    decide.mockResolvedValue({ redirect: "https://claude.ai/cb?code=c" });
    renderAt("/oauth/authorize?rid=rid-1");

    expect((await screen.findByLabelText("Access")).textContent).toBe("Read and write");
    expect(screen.getByText(/It can also resolve, ignore, reopen and assign their issues/)).toBeDefined();
    chooseAccess("Read only");
    expect(screen.getByText(/It cannot change anything/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(decide).toHaveBeenCalledWith("rid-1", true, "read"));
  });

  it("grants write access to an app that asked for read only when the user chooses it", async () => {
    signedIn();
    describeRequest.mockResolvedValue({ consent });
    decide.mockResolvedValue({ redirect: "https://claude.ai/cb?code=c" });
    renderAt("/oauth/authorize?rid=rid-1");

    expect((await screen.findByLabelText("Access")).textContent).toBe("Read only");
    chooseAccess("Read and write");
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(decide).toHaveBeenCalledWith("rid-1", true, "read_write"));
  });

  it("never preselects admin for an owner, and grants it when chosen", async () => {
    signedIn("owner");
    describeRequest.mockResolvedValue({ consent: { ...consent, requested_write: true } });
    decide.mockResolvedValue({ redirect: "https://claude.ai/cb?code=c" });
    renderAt("/oauth/authorize?rid=rid-1");

    expect((await screen.findByLabelText("Access")).textContent).toBe("Read and write");
    chooseAccess("Admin");
    expect(screen.getByText(/It will have admin access to every project/)).toBeDefined();
    expect(screen.queryByText(/It will read the issues/)).toBeNull();
    expect(screen.queryByText(/The app asks to resolve/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(decide).toHaveBeenCalledWith("rid-1", true, "admin"));
  });

  it("keeps the request open when the server refuses the chosen access", async () => {
    signedIn("owner");
    describeRequest.mockResolvedValue({ consent });
    decide.mockRejectedValueOnce(new ApiError(403, "owner role required"));
    decide.mockResolvedValueOnce({ redirect: "https://claude.ai/cb?code=c" });
    renderAt("/oauth/authorize?rid=rid-1");

    await screen.findByLabelText("Access");
    chooseAccess("Admin");
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await screen.findByText("Access not granted");
    chooseAccess("Read only");
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(assign).toHaveBeenCalledWith("https://claude.ai/cb?code=c"));
    expect(decide).toHaveBeenLastCalledWith("rid-1", true, "read");
  });

  it("does not offer admin access to a member", async () => {
    signedIn("member");
    describeRequest.mockResolvedValue({ consent });
    renderAt("/oauth/authorize?rid=rid-1");

    openAccess(await screen.findByLabelText("Access"));
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["Read only", "Read and write"]);
  });

  it("marks a self-registered loopback client", async () => {
    signedIn();
    describeRequest.mockResolvedValue({
      consent: { ...consent, client_name: "CLI", client_host: null, verified: false, redirect_host: "127.0.0.1", loopback_redirect: true }
    });
    renderAt("/oauth/authorize?rid=rid-1");

    await screen.findByText("Unverified");
    expect(screen.getByText("An app on this computer")).toBeDefined();
  });

  it("denies through the stored request", async () => {
    signedIn();
    describeRequest.mockResolvedValue({ consent });
    decide.mockResolvedValue({ redirect: "https://claude.ai/cb?error=access_denied" });
    renderAt("/oauth/authorize?rid=rid-1");

    fireEvent.click(await screen.findByRole("button", { name: "Deny" }));
    await waitFor(() => expect(decide).toHaveBeenCalledWith("rid-1", false, "read"));
    expect(assign).toHaveBeenCalledWith("https://claude.ai/cb?error=access_denied");
  });

  it.each([
    ["a refusal", () => describeRequest.mockResolvedValue({ refusal: { message: "This client is not registered with Faultline." } }), "This client is not registered with Faultline."],
    ["an expired request", () => describeRequest.mockRejectedValue(new ApiError(404, "gone")), "This request has expired"]
  ])("shows %s instead of the decision", async (_name, arrange, text) => {
    signedIn();
    arrange();
    renderAt("/oauth/authorize?rid=rid-1");

    await screen.findByText(text);
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it("follows a redirect-able refusal straight back to the client", async () => {
    signedIn();
    describeRequest.mockResolvedValue({ redirect: "http://127.0.0.1:5000/cb?error=invalid_request" });
    renderAt("/oauth/authorize?rid=rid-1");

    await waitFor(() => expect(assign).toHaveBeenCalledWith("http://127.0.0.1:5000/cb?error=invalid_request"));
  });

  it("says OAuth is not enabled for a stored request once the server has no OAuth routes", async () => {
    signedIn();
    describeRequest.mockRejectedValue(new ApiError(404, "mcp oauth is not enabled on this server"));
    renderAt("/oauth/authorize?rid=rid-1");

    await screen.findByText("Connecting apps is not enabled");
    expect(screen.queryByText("This request has expired")).toBeNull();
  });

  it("says OAuth is not enabled when the server has no OAuth routes", async () => {
    session.mockReturnValue({ session: { state: "anonymous" } } as unknown as ReturnType<typeof useSession>);
    start.mockRejectedValue(new ApiError(404, "mcp oauth is not enabled on this server"));
    renderAt("/oauth/authorize?client_id=x");

    await screen.findByText("Connecting apps is not enabled");
  });
});
