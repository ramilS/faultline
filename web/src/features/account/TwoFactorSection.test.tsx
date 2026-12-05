import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: {
    getMfaStatus: vi.fn(),
    beginMfaSetup: vi.fn(),
    enableMfa: vi.fn(),
    regenerateRecoveryCodes: vi.fn(),
    disableMfa: vi.fn()
  }
}));

import { ApiError, type MfaStatus } from "@/api";
import { api } from "@/apiClient";

import { TwoFactorSection } from "./TwoFactorSection";

const off: MfaStatus = { available: true, enabled: false, recovery_codes_remaining: 0 };
const on: MfaStatus = { available: true, enabled: true, recovery_codes_remaining: 7 };

afterEach(() => {
  vi.clearAllMocks();
});

describe("TwoFactorSection", () => {
  it("enrolls with the password, a QR code and a confirming code, then shows the recovery codes", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValueOnce(off).mockResolvedValueOnce(on);
    vi.mocked(api.beginMfaSetup).mockResolvedValue({
      secret: "JBSWY3DPEHPK3PXP",
      otpauth_uri: "otpauth://totp/Faultline:ann%40example.com?secret=JBSWY3DPEHPK3PXP&issuer=Faultline"
    });
    vi.mocked(api.enableMfa).mockResolvedValue(["aaaaa-bbbbb", "ccccc-ddddd"]);
    render(<TwoFactorSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Set up two-factor authentication" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "correct horse" } });
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect(await screen.findByRole("img", { name: "Two-factor setup QR code" })).toBeDefined();
    expect(screen.getByLabelText("Setup key").textContent).toBe("JBSWY3DPEHPK3PXP");
    expect(api.beginMfaSetup).toHaveBeenCalledWith("correct horse");

    fireEvent.change(screen.getByLabelText("Authentication code"), { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "Turn on" }));

    const codes = await screen.findByRole("list", { name: "Recovery codes" });
    expect(within(codes).getAllByRole("listitem").map((item) => item.textContent)).toEqual(["aaaaa-bbbbb", "ccccc-ddddd"]);
    expect(api.enableMfa).toHaveBeenCalledWith("123456");

    fireEvent.click(screen.getByRole("button", { name: "I have stored them" }));
    expect(await screen.findByText(/7 recovery codes left/)).toBeDefined();
  });

  it("keeps the setup form and shows the server's reason when the password is wrong", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue(off);
    vi.mocked(api.beginMfaSetup).mockRejectedValue(new ApiError(403, "current password is incorrect"));
    render(<TwoFactorSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Set up two-factor authentication" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "wrong" } });
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect((await screen.findByRole("alert")).textContent).toBe("current password is incorrect");
    expect(screen.getByLabelText("Current password")).toBeDefined();
  });

  it("turns two-factor off with the password and a code", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValueOnce(on).mockResolvedValueOnce(off);
    vi.mocked(api.disableMfa).mockResolvedValue();
    render(<TwoFactorSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Turn off" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "correct horse" } });
    fireEvent.change(screen.getByLabelText("Authentication or recovery code"), { target: { value: "654321" } });
    fireEvent.click(screen.getByRole("button", { name: "Turn off" }));

    expect(await screen.findByRole("button", { name: "Set up two-factor authentication" })).toBeDefined();
    expect(api.disableMfa).toHaveBeenCalledWith("correct horse", "654321");
  });

  it("says how long to wait when attempts are throttled", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue(on);
    vi.mocked(api.regenerateRecoveryCodes).mockRejectedValue(new ApiError(429, "too many attempts", 12));
    render(<TwoFactorSection />);

    fireEvent.click(await screen.findByRole("button", { name: "New recovery codes" }));
    fireEvent.change(screen.getByLabelText("Authentication code"), { target: { value: "111111" } });
    fireEvent.click(screen.getByRole("button", { name: "Generate new codes" }));

    expect((await screen.findByRole("alert")).textContent).toBe("Too many attempts. Try again in 12 seconds.");
  });

  it("leaves two-factor to the identity provider for an SSO account", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue({ available: false, enabled: false, recovery_codes_remaining: 0 });
    render(<TwoFactorSection />);

    expect(await screen.findByText(/identity provider handles two-factor authentication/)).toBeDefined();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
