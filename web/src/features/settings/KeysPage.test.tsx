import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { expect, it, vi } from "vitest";

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({
    state: { status: "ready", projects: [{ id: 1, slug: "acme", name: "Acme", platform: "go" }] },
    reload: vi.fn()
  })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, name: "Ada", role: "member" } } })
}));

vi.mock("@/apiClient", () => ({ api: { listKeys: vi.fn() } }));

import type { Key } from "@/api";
import { api } from "@/apiClient";

import { KeysPage } from "./KeysPage";

const key: Key = {
  id: 1,
  project_id: 1,
  public_key: "abc",
  rate_limit_rps: 10,
  rate_limit_burst: 20,
  revoked_at: null
};

it("points a reader whose events do not arrive to filters and limits", async () => {
  vi.mocked(api.listKeys).mockResolvedValue([key]);
  render(
    <MemoryRouter initialEntries={["/acme/settings/keys"]}>
      <Routes>
        <Route path="/:slug/settings/keys" element={<KeysPage />} />
      </Routes>
    </MemoryRouter>
  );
  expect((await screen.findByRole("link", { name: "filters and limits" })).getAttribute("href")).toBe(
    "/acme/settings/filters"
  );
});
