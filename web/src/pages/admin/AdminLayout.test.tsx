import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import "@/i18n";

import AdminLayout, { AdminIndex } from "./AdminLayout";

const phone = vi.hoisted(() => ({ value: false }));
const me = vi.hoisted(() => ({ data: undefined as unknown }));
vi.mock("@/api/hooks", () => ({ useMe: () => me }));
vi.mock("@/hooks/useIsMobile", () => ({ useIsMobile: () => phone.value }));

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="admin" element={<AdminLayout />}>
          <Route index element={<AdminIndex />} />
          <Route path="dashboard" element={<p>dashboard</p>} />
          <Route path="users" element={<p>usuarios-page</p>} />
          <Route path="libraries" element={<p>bibliotecas-page</p>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  );
}

afterEach(() => {
  phone.value = false;
  me.data = undefined;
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

describe("AdminLayout con permisos", () => {
  const admin = (permissions: Record<string, boolean>) => ({ id: "u", role: "admin", is_owner: false, ...permissions });

  it("no ofrece secciones que el servidor va a rechazar", () => {
    me.data = admin({ can_manage_iptv: true });
    renderAt("/admin/dashboard");
    // La TV en vivo está en Bibliotecas: basta uno de los dos permisos.
    expect(screen.getByRole("link", { name: "Libraries" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Users" })).toBeNull();
    for (const name of ["Database", "Sources", "HubPlay TV", "Playback", "Network & access"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
  });

  it("entrar por la dirección a una sección sin permiso lo explica", () => {
    me.data = admin({ can_manage_libraries: true });
    renderAt("/admin/users");
    expect(screen.queryByText("usuarios-page")).toBeNull();
    expect(screen.getByRole("heading", { name: /permission/i })).toBeInTheDocument();
  });

  it("al owner se le enseña lo que es solo suyo", () => {
    me.data = admin({ is_owner: true });
    renderAt("/admin/dashboard");
    for (const name of ["Database", "Sources", "HubPlay TV", "Playback", "Network & access"]) {
      expect(screen.getByRole("link", { name })).toBeInTheDocument();
    }
  });
});
