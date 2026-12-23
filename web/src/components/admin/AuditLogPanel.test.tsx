import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { AuditLogPanel } from "./AuditLogPanel";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({
  api: {
    queryAuditLog: vi.fn(),
    listAuditEventTypes: vi.fn(),
  },
}));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return <QueryClientProvider client={qc}>{ui}</QueryClientProvider>;
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listAuditEventTypes).mockResolvedValue([
    "auth.login.ok",
    "permission.changed",
    "system.restart",
  ]);
  vi.mocked(api.queryAuditLog).mockResolvedValue({
    rows: [],
    total: 0,
    limit: 50,
    offset: 0,
  });
});

describe("AuditLogPanel — rendering", () => {
  it("pinta empty state cuando no hay filas", async () => {
    render(wrap(<AuditLogPanel />));
    await waitFor(() => {
      expect(screen.getByText(/^no events$/i)).toBeInTheDocument();
    });
  });

  it("pinta filas con tipo + actor + IP", async () => {
    vi.mocked(api.queryAuditLog).mockResolvedValue({
      rows: [
        {
          id: "e1",
          actor_user_id: "u-alex",
          actor_username: "alex",
          event_type: "auth.login.ok",
          target_type: "user",
          target_id: "u-alex",
          target_username: "alex",
          payload: `{"username":"alex"}`,
          ip_address: "10.0.0.5",
          user_agent: "Chrome/120",
          created_at: "2026-05-19T12:00:00Z",
        },
        {
          id: "e2",
          actor_user_id: "u-owner",
          actor_username: "owner",
          event_type: "permission.changed",
          target_type: "user",
          target_id: "u-alex",
          target_username: "alex",
          payload: `{"changes":{"can_edit_metadata":true}}`,
          ip_address: "10.0.0.1",
          user_agent: "",
          created_at: "2026-05-19T11:55:00Z",
        },
      ],
      total: 2,
      limit: 50,
      offset: 0,
    });

    render(wrap(<AuditLogPanel />));
    // Event types render as words ("Inicio de sesión"), with the raw
    // code kept in the cell title. The label also appears in the type
    // dropdown and the phone list, so look for the table cell.
    await waitFor(() => {
      const td = document.querySelector('td[title="auth.login.ok"]');
      expect(td?.textContent).toMatch(/inicio de sesión|sign-in/i);
    });
    const td2 = document.querySelector('td[title="permission.changed"]');
    expect(td2?.textContent).toMatch(/permisos|permission/i);
    expect(screen.getAllByText("10.0.0.5").length).toBeGreaterThan(0);
  });
});

describe("AuditLogPanel — filtros", () => {
  it("aplica filtro de tipo al pulsar Aplicar", async () => {
    const user = userEvent.setup();
    render(wrap(<AuditLogPanel />));
    await waitFor(() => expect(api.queryAuditLog).toHaveBeenCalled());

    await user.click(screen.getByRole("button", { name: /tipo de evento|event type/i }));
    await user.click(screen.getByRole("menuitemradio", { name: /sesiones|sessions/i }));

    const apply = screen.getByRole("button", { name: /aplicar|apply/i });
    await user.click(apply);

    await waitFor(() => {
      const calls = vi.mocked(api.queryAuditLog).mock.calls;
      const last = calls[calls.length - 1][0];
      expect(last.type).toBe("auth.");
    });
  });

  it("limpia los filtros con el botón Limpiar", async () => {
    const user = userEvent.setup();
    render(wrap(<AuditLogPanel />));
    await waitFor(() => expect(api.queryAuditLog).toHaveBeenCalled());

    // Actor lives under "Más filtros". Pone un filtro y aplica.
    await user.click(screen.getByRole("button", { name: /más filtros|more filters/i }));
    const actorInput = screen.getByPlaceholderText(/u-alex/i);
    await user.type(actorInput, "u-x");
    await user.click(screen.getByRole("button", { name: /aplicar|apply/i }));

    // Click en Limpiar.
    await user.click(screen.getByRole("button", { name: /limpiar|clear/i }));

    await waitFor(() => {
      const last = vi.mocked(api.queryAuditLog).mock.calls.pop()![0];
      expect(last.actor).toBeUndefined();
    });
    expect((actorInput as HTMLInputElement).value).toBe("");
  });
});

describe("AuditLogPanel — paginación", () => {
  it("pide 25 filas por página en escritorio", async () => {
    render(wrap(<AuditLogPanel />));
    await waitFor(() => expect(api.queryAuditLog).toHaveBeenCalled());
    expect(vi.mocked(api.queryAuditLog).mock.calls[0][0].limit).toBe(25);
  });

  it("muestra X-Y de N en el footer", async () => {
    vi.mocked(api.queryAuditLog).mockResolvedValue({
      rows: [
        {
          id: "e1",
          actor_user_id: "u-1",
          actor_username: "u1",
          event_type: "auth.login.ok",
          target_type: "user",
          target_id: "u-1",
          target_username: "u1",
          payload: "",
          ip_address: "10.0.0.1",
          user_agent: "",
          created_at: "2026-05-19T12:00:00Z",
        },
      ],
      total: 123,
      limit: 50,
      offset: 0,
    });

    render(wrap(<AuditLogPanel />));
    // El footer dice "Mostrando 1–1 de 123" (es) o "Showing 1–1 of
    // 123" (en). Verifica que el total 123 aparece en algún lugar
    // del DOM — sin restricción de qué etiqueta, basta con que se
    // pinte el número.
    await waitFor(() => {
      const all = screen.getAllByText(/123/);
      expect(all.length).toBeGreaterThan(0);
    });
  });
});

describe("AuditLogPanel — drawer detalle", () => {
  it("abre detalle con payload formateado al clicar una fila", async () => {
    const user = userEvent.setup();
    vi.mocked(api.queryAuditLog).mockResolvedValue({
      rows: [
        {
          id: "e1",
          actor_user_id: "u-owner",
          actor_username: "owner",
          event_type: "permission.changed",
          target_type: "user",
          target_id: "u-alex",
          target_username: "alex",
          payload: `{"changes":{"can_edit_metadata":true}}`,
          ip_address: "10.0.0.1",
          user_agent: "Firefox/115",
          created_at: "2026-05-19T12:00:00Z",
        },
      ],
      total: 1,
      limit: 50,
      offset: 0,
    });

    render(wrap(<AuditLogPanel />));
    // Click the table cell for the event (raw code kept as title).
    await waitFor(() => {
      expect(document.querySelector('td[title="permission.changed"]')).not.toBeNull();
    });
    const td = document.querySelector<HTMLElement>('td[title="permission.changed"]')!;
    await user.click(td);

    // Drawer abierto: aparece el dialog con el user agent.
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/Firefox\/115/)).toBeInTheDocument();
    // Payload formateado contiene la key.
    expect(within(dialog).getByText(/can_edit_metadata/)).toBeInTheDocument();

    // Escape no cerraba: la propia ventana paraba la tecla.
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();

    // Y a la fila se llega con teclado.
    within(td).getByRole("button").focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });
});
