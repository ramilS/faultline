import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { ManagedUser } from "@/api";
import { Table, TableBody } from "@/components/ui/table";

import { UserRow } from "./UserRow";

const OWNER: ManagedUser = {
  id: 1,
  name: "Ada",
  email: "ada@example.com",
  role: "owner",
  deactivated_at: null,
  created_at: "2026-09-01T00:00:00Z"
};

function renderRow(isSelf: boolean) {
  render(
    <Table>
      <TableBody>
        <UserRow
          user={OWNER}
          isSelf={isSelf}
          onSetPasswordRequested={vi.fn()}
          onDeactivateRequested={vi.fn()}
          onReactivateRequested={vi.fn()}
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
});
