import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: {
    getMfaStatus: vi.fn(),
    beginMfaSetup: vi.fn(),
    enableMfa: vi.fn(),
    regenerateRecoveryCodes: vi.fn(),
    disableMfa: vi.fn(),
    changeOwnPassword: vi.fn()
  }
}));

import { ApiError, type MfaStatus } from "@/api";
import { api } from "@/apiClient";

import { SignInSection } from "./SignInSection";

const off: MfaStatus = { available: true, enabled: false, recovery_codes_remaining: 0 };
const on: MfaStatus = { available: true, enabled: true, recovery_codes_remaining: 7 };

afterEach(() => {
  vi.clearAllMocks();
});

describe("SignInSection", () => {
  it("enrolls with the password, a QR code and a confirming code, then shows the recovery codes", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValueOnce(off).mockResolvedValueOnce(on);
    vi.mocked(api.beginMfaSetup).mockResolvedValue({
      secret: "JBSWY3DPEHPK3PXP",
      otpauth_uri: "otpauth://totp/Faultline:ann%40example.com?secret=JBSWY3DPEHPK3PXP&issuer=Faultline"
    });
    vi.mocked(api.enableMfa).mockResolvedValue(["aaaaa-bbbbb", "ccccc-ddddd"]);
    render(<SignInSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Set up" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "correct horse" } });
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect(await screen.findByRole("img", { name: "Two-factor setup QR code" })).toBeDefined();
    expect(screen.getByLabelText("Setup key").textContent).toBe("JBSWY3DPEHPK3PXP");
    expect(api.beginMfaSetup).toHaveBeenCalledWith("correct horse");

    fireEvent.change(screen.getByLabelText("6-digit code from the app"), { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "Turn on" }));

    const codes = await screen.findByRole("list", { name: "Recovery codes" });
    expect(within(codes).getAllByRole("listitem").map((item) => item.textContent)).toEqual(["aaaaa-bbbbb", "ccccc-ddddd"]);
    expect(api.enableMfa).toHaveBeenCalledWith("123456");

    fireEvent.keyDown(codes, { key: "Escape" });
    expect(screen.getByRole("list", { name: "Recovery codes" })).toBe(codes);

    fireEvent.click(screen.getByRole("button", { name: "I have stored them" }));
    expect(await screen.findByText(/7 recovery codes left/)).toBeDefined();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("keeps the setup form and shows the server's reason when the password is wrong", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue(off);
    vi.mocked(api.beginMfaSetup).mockRejectedValue(new ApiError(403, "current password is incorrect"));
    render(<SignInSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Set up" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "wrong" } });
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));

    expect((await screen.findByRole("alert")).textContent).toBe("current password is incorrect");
    expect(screen.getByLabelText("Current password")).toBeDefined();
  });

  it("turns two-factor off with the password and a code", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValueOnce(on).mockResolvedValueOnce(off);
    vi.mocked(api.disableMfa).mockResolvedValue();
    render(<SignInSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Turn off" }));
    fireEvent.change(screen.getByLabelText("Current password"), { target: { value: "correct horse" } });
    fireEvent.change(screen.getByLabelText("Authentication or recovery code"), { target: { value: "654321" } });
    fireEvent.click(screen.getByRole("button", { name: "Turn off" }));

    expect(await screen.findByRole("button", { name: "Set up" })).toBeDefined();
    expect(api.disableMfa).toHaveBeenCalledWith("correct horse", "654321");
  });

  it("says how long to wait when attempts are throttled", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue(on);
    vi.mocked(api.regenerateRecoveryCodes).mockRejectedValue(new ApiError(429, "too many attempts", 12));
    render(<SignInSection />);

    fireEvent.click(await screen.findByRole("button", { name: "New recovery codes" }));
    fireEvent.change(screen.getByLabelText("Authentication code"), { target: { value: "111111" } });
    fireEvent.click(screen.getByRole("button", { name: "Generate new codes" }));

    expect((await screen.findByRole("alert")).textContent).toBe("Too many attempts. Try again in 12 seconds.");
  });

  it("changes the password in a dialog that closes once the server accepts it", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue(off);
    vi.mocked(api.changeOwnPassword).mockResolvedValue();
    render(<SignInSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Change password" }));
    const dialog = await screen.findByRole("dialog", { name: "Change password" });
    fireEvent.change(within(dialog).getByLabelText("Current password"), { target: { value: "old password 123" } });
    fireEvent.change(within(dialog).getByLabelText("New password"), { target: { value: "new password 4567" } });
    fireEvent.change(within(dialog).getByLabelText("Confirm new password"), { target: { value: "new password 4567" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Update password" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.changeOwnPassword).toHaveBeenCalledWith("old password 123", "new password 4567");
  });

  it("leaves two-factor to the identity provider for an SSO account", async () => {
    vi.mocked(api.getMfaStatus).mockResolvedValue({ available: false, enabled: false, recovery_codes_remaining: 0 });
    render(<SignInSection />);

    expect(await screen.findByText(/handles your password and two-factor authentication/)).toBeDefined();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
