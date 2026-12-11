import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import "@/i18n";

import AdminLayout, { AdminIndex } from "./AdminLayout";

const phone = vi.hoisted(() => ({ value: false }));
vi.mock("@/hooks/useIsMobile", () => ({ useIsMobile: () => phone.value }));

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="admin" element={<AdminLayout />}>
          <Route index element={<AdminIndex />} />
          <Route path="dashboard" element={<p>dashboard</p>} />
          <Route path="users" element={<p>usuarios-page</p>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  );
}

afterEach(() => {
  phone.value = false;
});

describe("AdminLayout en móvil", () => {
  it("la portada es la lista de secciones y cada una lleva a su página", () => {
    phone.value = true;
    renderAt("/admin");
    expect(screen.queryByText("dashboard")).toBeNull();
    const list = screen.getByRole("heading", { level: 1 }).closest("nav")!;
    fireEvent.click(within(list).getByRole("link", { name: /^Users/ }));
    expect(screen.getByText("usuarios-page")).toBeInTheDocument();
  });

  it("dentro de una sección hay vuelta a la lista", () => {
    phone.value = true;
    renderAt("/admin/users");
    fireEvent.click(screen.getByRole("link", { name: "Administration" }));
    expect(screen.getByRole("heading", { name: "Administration", level: 1 })).toBeInTheDocument();
  });

  it("en PC la portada sigue siendo el panel", () => {
    renderAt("/admin");
    expect(screen.getByText("dashboard")).toBeInTheDocument();
  });
});
