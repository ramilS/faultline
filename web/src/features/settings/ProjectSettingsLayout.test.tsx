import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { Link, MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vitest";

import { ProjectSettingsLayout } from "./ProjectSettingsLayout";

function SecretScreen() {
  const [secret, setSecret] = useState("");
  return (
    <>
      <button onClick={() => setSecret("shop-secret")}>Create</button>
      <p>{secret}</p>
      <Link to="/billing/settings/keys">Billing</Link>
    </>
  );
}

describe("ProjectSettingsLayout", () => {
  it("forgets a revealed secret when the project changes within a section", () => {
    render(
      <MemoryRouter initialEntries={["/shop/settings/keys"]}>
        <Routes>
          <Route path="/:slug/settings" element={<ProjectSettingsLayout />}>
            <Route path="keys" element={<SecretScreen />} />
          </Route>
        </Routes>
      </MemoryRouter>
    );
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    screen.getByText("shop-secret");

    fireEvent.click(screen.getByRole("link", { name: "Billing" }));

    expect(screen.queryByText("shop-secret")).toBeNull();
  });
});
