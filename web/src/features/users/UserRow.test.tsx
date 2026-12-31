import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { ListedUser } from "@/api";
import { Table, TableBody } from "@/components/ui/table";

import { UserRow } from "./UserRow";

const OWNER: ListedUser = {
  id: 1,
  name: "Ada",
  email: "ada@example.com",
  role: "owner",
  kind: "human",
  deactivated_at: null,
  created_at: "2026-09-01T00:00:00Z",
  mfa_enabled: false
};

function renderRow(isSelf: boolean, user: ListedUser = OWNER, passwords = true) {
  render(
    <Table>
      <TableBody>
        <UserRow
          user={user}
          isSelf={isSelf}
          onRenameRequested={vi.fn()}
          onSetPasswordRequested={passwords ? vi.fn() : undefined}
          onDeactivateRequested={vi.fn()}
          onReactivateRequested={vi.fn()}
          onResetMfaRequested={vi.fn()}
        />
      </TableBody>
    </Table>
  );
}

describe("UserRow", () => {
  it.each([
    { row: "the signed-in user's own row", isSelf: true },
    { row: "another user's row", isSelf: false }
  ])("shows the role without a way to change it in $row", ({ isSelf }) => {
    renderRow(isSelf);

    expect(screen.queryByRole("combobox")).toBeNull();
    expect(screen.getByText("owner")).toBeDefined();
  });

  it.each([
    { row: "another user with two-factor on", isSelf: false, mfa: true, offered: true },
    { row: "another user with two-factor off", isSelf: false, mfa: false, offered: false },
    { row: "the signed-in user's own row", isSelf: true, mfa: true, offered: false }
  ])("offers a two-factor reset only for $row", ({ isSelf, mfa, offered }) => {
    renderRow(isSelf, { ...OWNER, mfa_enabled: mfa });

    const reset = screen.queryByRole("button", { name: "Reset two-factor authentication for ada@example.com" });
    expect(reset !== null).toBe(offered);
  });

  it.each([
    { members: "may have a password", passwords: true, offered: true },
    { members: "sign in only with SSO", passwords: false, offered: false }
  ])("offers Set password when members $members", ({ passwords, offered }) => {
    renderRow(false, { ...OWNER, id: 2, role: "member", email: "bob@example.com" }, passwords);

    expect(screen.queryByRole("button", { name: "Set password for bob@example.com" }) !== null).toBe(offered);
  });
});
