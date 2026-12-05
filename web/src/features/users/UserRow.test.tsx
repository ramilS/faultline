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
  deactivated_at: null,
  created_at: "2026-09-01T00:00:00Z",
  mfa_enabled: false
};

function renderRow(isSelf: boolean, user: ListedUser = OWNER) {
  render(
    <Table>
      <TableBody>
        <UserRow
          user={user}
          isSelf={isSelf}
          onSetPasswordRequested={vi.fn()}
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
});
