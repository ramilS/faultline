import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({ api: { listProjects: vi.fn(), getGroup: vi.fn(), listUsers: vi.fn() } }));

import type { Group, GroupDetail, ListedUser, Project } from "@/api";
import { api } from "@/apiClient";

import { GroupProjectsDialog } from "./GroupProjectsDialog";

const group = { id: 1, name: "Backend" } as Group;
const users = [
  { id: 7, name: "Triage bot", kind: "agent" },
  { id: 8, name: "Other bot", kind: "agent" },
  { id: 9, name: "Ada", kind: "human" }
] as ListedUser[];

describe("GroupProjectsDialog", () => {
  it.each([
    { members: [7, 9], warned: true },
    { members: [9], warned: false }
  ])("names the agents among members $members", async ({ members, warned }) => {
    vi.mocked(api.listProjects).mockResolvedValue([{ id: 3, slug: "web", name: "Web" } as Project]);
    vi.mocked(api.getGroup).mockResolvedValue({ ...group, user_ids: members, project_ids: [3] } as GroupDetail);
    vi.mocked(api.listUsers).mockResolvedValue(users);
    render(<GroupProjectsDialog group={group} onClose={vi.fn()} onUpdated={vi.fn()} onMissing={vi.fn()} />);

    await screen.findByLabelText("Include Web");
    expect(screen.queryByText("Triage bot") !== null).toBe(warned);
    expect(screen.queryByText("Other bot")).toBeNull();
  });
});
