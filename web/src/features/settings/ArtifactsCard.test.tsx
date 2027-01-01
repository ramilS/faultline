import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const signedIn = vi.hoisted(() => ({ role: "owner" as "owner" | "member" }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: signedIn.role } } })
}));

vi.mock("@/apiClient", () => ({ api: { listArtifacts: vi.fn(), deleteArtifact: vi.fn() } }));

import { ApiError, type ArtifactPage } from "@/api";
import { api } from "@/apiClient";
import { ArtifactsCard } from "./ArtifactsCard";

const listArtifacts = vi.mocked(api.listArtifacts);
const deleteArtifact = vi.mocked(api.deleteArtifact);

function renderCard(address = "/acme/settings/debug-files") {
  return render(
    <MemoryRouter initialEntries={[address]}>
      <ArtifactsCard slug="acme" />
    </MemoryRouter>
  );
}

const firstPage: ArtifactPage = {
  artifacts: [
    { id: 1, releases: ["web@1"], type: "source_map", content_sha256: "aaaa", size_bytes: 1024, uploaded_at: "2026-10-18T12:00:00Z", last_used_at: null, references: [{ release: "web@1", generated_path: "/app.js" }, { debug_id: "debug-one" }] },
    { id: 2, releases: ["app@4", "app@3", "app@2", "app@1"], type: "proguard_mapping", mapping_uuid: "mapping-one", size_bytes: 2048, uploaded_at: "2026-10-18T11:00:00Z", last_used_at: "2026-10-18T13:00:00Z" }
  ],
  next_cursor: "next"
};

describe("ArtifactsCard", () => {
  beforeEach(() => {
    signedIn.role = "owner";
    listArtifacts.mockReset();
    deleteArtifact.mockReset();
    Element.prototype.scrollIntoView = vi.fn();
  });

  it("renders mixed artifact metadata and appends the next page", async () => {
    listArtifacts.mockResolvedValueOnce(firstPage).mockResolvedValueOnce({
      artifacts: [{ id: 3, releases: [], type: "native_debug_file", content_sha256: "bbbb", size_bytes: 4096, uploaded_at: "2026-10-18T10:00:00Z", last_used_at: null, references: [{ debug_id: "native-one", cpu_name: "arm64" }] }],
      next_cursor: null
    });
    renderCard();

    expect(await screen.findByText("/app.js in web@1")).toBeDefined();
    expect(screen.getByText("Debug ID debug-one")).toBeDefined();
    expect(screen.getByText("mapping-one")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Load more" }));

    expect(await screen.findByText("native-one (arm64)")).toBeDefined();
    expect(screen.getByText("/app.js in web@1")).toBeDefined();
    expect(listArtifacts).toHaveBeenLastCalledWith("acme", { cursor: "next" });
  });

  it("names the releases of each file and counts the ones it leaves out", async () => {
    listArtifacts.mockResolvedValueOnce(firstPage);
    renderCard();

    const mapping = (await screen.findByText("mapping-one")).closest("tr")!;
    expect(within(mapping).getByText("app@4")).toBeDefined();
    expect(within(mapping).queryByText("app@1")).toBeNull();
    expect(within(mapping).getByText("+1 more").getAttribute("title")).toBe("app@1");
    expect(within(screen.getByText("sha256:aaaa").closest("tr")!).getByText("web@1")).toBeDefined();
  });

  it("deletes a file after a confirmation and keeps the other rows", async () => {
    listArtifacts.mockResolvedValueOnce(firstPage);
    deleteArtifact.mockResolvedValueOnce(undefined);
    renderCard();

    fireEvent.click(await screen.findByRole("button", { name: "Delete mapping-one" }));
    expect(deleteArtifact).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "Delete file" }));

    await waitFor(() => expect(screen.queryByText("mapping-one")).toBeNull());
    expect(deleteArtifact).toHaveBeenCalledWith("acme", "proguard_mapping", 2);
    expect(screen.getByText("sha256:aaaa")).toBeDefined();
    expect(listArtifacts).toHaveBeenCalledTimes(1);
  });

  it("loads the list again when the last loaded file is deleted", async () => {
    listArtifacts.mockResolvedValueOnce({ artifacts: firstPage.artifacts.slice(0, 1), next_cursor: "next" }).mockResolvedValueOnce({ artifacts: firstPage.artifacts.slice(1), next_cursor: null });
    deleteArtifact.mockResolvedValueOnce(undefined);
    renderCard();

    fireEvent.click(await screen.findByRole("button", { name: "Delete sha256:aaaa" }));
    fireEvent.click(await screen.findByRole("button", { name: "Delete file" }));

    expect(await screen.findByText("mapping-one")).toBeDefined();
  });

  it("keeps the file and says why when deleting fails", async () => {
    listArtifacts.mockResolvedValueOnce(firstPage);
    deleteArtifact.mockRejectedValueOnce(new ApiError(404, "artifact not found"));
    renderCard();

    fireEvent.click(await screen.findByRole("button", { name: "Delete mapping-one" }));
    fireEvent.click(await screen.findByRole("button", { name: "Delete file" }));

    expect((await screen.findByRole("alert")).textContent).toBe("artifact not found");
    expect(screen.getAllByText("mapping-one").length).toBeGreaterThan(0);
  });

  it("offers a member no way to delete", async () => {
    signedIn.role = "member";
    listArtifacts.mockResolvedValueOnce(firstPage);
    renderCard();

    await screen.findByText("mapping-one");
    expect(screen.queryByRole("button", { name: /^Delete/ })).toBeNull();
  });

  it("preserves existing rows and offers retry when load more fails", async () => {
    listArtifacts.mockResolvedValueOnce(firstPage).mockRejectedValueOnce(new Error("temporary failure")).mockResolvedValueOnce({ artifacts: [], next_cursor: null });
    renderCard();
    await screen.findByText("mapping-one");
    fireEvent.click(screen.getByRole("button", { name: "Load more" }));

    expect(await screen.findByText("temporary failure")).toBeDefined();
    expect(screen.getByText("mapping-one")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(listArtifacts).toHaveBeenCalledTimes(3));
  });

  it("opens with the file type the address names", async () => {
    listArtifacts.mockResolvedValueOnce({ artifacts: [], next_cursor: null });
    renderCard("/acme/settings/debug-files?type=proguard_mapping");

    expect(await screen.findByText("No files of this type")).toBeDefined();
    expect(listArtifacts).toHaveBeenCalledWith("acme", { type: "proguard_mapping" });
  });

  it("reloads with the selected artifact type", async () => {
    listArtifacts.mockResolvedValue({ artifacts: [], next_cursor: null });
    renderCard();
    await screen.findByText("No files yet");

    fireEvent.click(screen.getByRole("combobox", { name: "File type" }));
    fireEvent.click(await screen.findByRole("option", { name: "Source map" }));

    await waitFor(() => expect(listArtifacts).toHaveBeenLastCalledWith("acme", { type: "source_map" }));
    expect(await screen.findByText("No files of this type")).toBeDefined();
  });

  it("re-enables pagination when the filter changes during load more", async () => {
    let resolveSuperseded: ((page: ArtifactPage) => void) | undefined;
    const superseded = new Promise<ArtifactPage>((resolve) => { resolveSuperseded = resolve; });
    listArtifacts
      .mockResolvedValueOnce(firstPage)
      .mockReturnValueOnce(superseded)
      .mockResolvedValueOnce({ artifacts: firstPage.artifacts.slice(0, 1), next_cursor: "filtered-next" });
    renderCard();
    await screen.findByText("mapping-one");

    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    fireEvent.click(screen.getByRole("combobox", { name: "File type" }));
    fireEvent.click(await screen.findByRole("option", { name: "Source map" }));

    await waitFor(() => expect(listArtifacts).toHaveBeenLastCalledWith("acme", { type: "source_map" }));
    expect((await screen.findByRole("button", { name: "Load more" }) as HTMLButtonElement).disabled).toBe(false);
    resolveSuperseded?.({ artifacts: [], next_cursor: null });
  });
});
