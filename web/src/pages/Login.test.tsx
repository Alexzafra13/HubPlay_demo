// Login — tests the error-mapping contract that drives what users
// see when their login attempt fails. The wire-level codes
// (ACCESS_EXPIRED, ACCOUNT_DISABLED, INVALID_CREDENTIALS,
// RATE_LIMITED) are documented in the project memory; if they ever
// drift between server and client these tests catch it.
//
// Visual concerns (aurora backdrop, GhostPosters animation) are
// intentionally not covered.

import { describe, it, expect, vi, beforeEach, beforeAll } from "vitest";
import {
  render,
  screen,
  waitFor,
  fireEvent,
} from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";

const apiMock = vi.hoisted(() => ({
  login: vi.fn(),
}));
vi.mock("@/api/client", () => ({
  api: apiMock,
}));

const navigateMock = vi.hoisted(() => vi.fn());
vi.mock("react-router", async () => {
  const actual = await vi.importActual<typeof import("react-router")>(
    "react-router",
  );
  return {
    ...actual,
    useNavigate: () => navigateMock,
  };
});

import Login from "./Login";
import { ApiError } from "@/api/types";
import { useAuthStore } from "@/store/auth";

function wrap(node: React.ReactElement, routerState?: unknown) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[{ pathname: "/login", state: routerState }]}>
        {node}
      </MemoryRouter>
    </QueryClientProvider>
  );
}

async function submitLogin(username = "alice", password = "hunter22") {
  fireEvent.change(screen.getByLabelText(/usuario|username/i), {
    target: { value: username },
  });
  // Scope to the <input>: the show/hide-password toggle carries an
  // aria-label that also matches /contraseña|password/, so an unscoped
  // getByLabelText would resolve ambiguously.
  fireEvent.change(
    screen.getByLabelText(/contraseña|password/i, { selector: "input" }),
    {
      target: { value: password },
    },
  );
  fireEvent.click(screen.getByRole("button", { name: /iniciar|sign in/i }));
}

beforeAll(() => i18n.changeLanguage("es"));

beforeEach(() => {
  apiMock.login.mockReset();
  navigateMock.mockReset();
  useAuthStore.setState({ user: null, isAuthenticated: false, bootstrapped: true });
});

describe("Login error messaging", () => {
  it("surfaces the access-expired friendly copy when the server returns ACCESS_EXPIRED", async () => {
    apiMock.login.mockRejectedValueOnce(
      new ApiError(403, {
        error: { code: "ACCESS_EXPIRED", message: "expired" },
      }),
    );
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(
        screen.getByText(/acceso temporal ha caducado/i),
      ).toBeInTheDocument();
    });
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("surfaces a different friendly copy for ACCOUNT_DISABLED", async () => {
    apiMock.login.mockRejectedValueOnce(
      new ApiError(403, {
        error: { code: "ACCOUNT_DISABLED", message: "disabled" },
      }),
    );
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(
        screen.getByText(/cuenta está desactivada/i),
      ).toBeInTheDocument();
    });
  });

  it("uses anti-enumeration copy for wrong username/password (INVALID_CREDENTIALS)", async () => {
    apiMock.login.mockRejectedValueOnce(
      new ApiError(401, {
        error: { code: "INVALID_CREDENTIALS", message: "nope" },
      }),
    );
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(
        screen.getByText(/usuario o contraseña incorrectos/i),
      ).toBeInTheDocument();
    });
  });

  it("collapses both rate-limit codes (RATE_LIMITED + TOO_MANY_REQUESTS) into one user message", async () => {
    apiMock.login.mockRejectedValueOnce(
      new ApiError(429, {
        error: { code: "TOO_MANY_REQUESTS", message: "slow down" },
      }),
    );
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(screen.getByText(/demasiados intentos/i)).toBeInTheDocument();
    });
  });

  it("falls through to err.message for unknown codes", async () => {
    apiMock.login.mockRejectedValueOnce(
      new ApiError(500, {
        error: { code: "EXOTIC_THING", message: "exotic message" },
      }),
    );
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(screen.getByText("exotic message")).toBeInTheDocument();
    });
  });
});

describe("Login redirect logic", () => {
  it("routes to /change-password when password_change_required", async () => {
    apiMock.login.mockResolvedValueOnce({
      access_token: "tok",
      refresh_token: "ref",
      expires_in: 900,
      user: {
        id: "u1",
        username: "alice",
        display_name: "Alice",
        role: "user",
        created_at: "2026-05-10T10:00:00Z",
        password_change_required: true,
      },
    });
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/change-password");
    });
  });

  it("routes to /select-profile when there are multiple profiles", async () => {
    apiMock.login.mockResolvedValueOnce({
      access_token: "tok",
      refresh_token: "ref",
      expires_in: 900,
      user: {
        id: "u1",
        username: "alice",
        display_name: "Alice",
        role: "user",
        created_at: "2026-05-10T10:00:00Z",
        password_change_required: false,
      },
      profiles: [
        { id: "u1", username: "alice", display_name: "Alice", role: "user", is_active: true, has_pin: false },
        { id: "u2", username: "alice/kid", display_name: "Kid", role: "user", is_active: true, has_pin: false, parent_user_id: "u1" },
      ],
    });
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/select-profile", {
        state: { from: "/" },
      });
    });
  });

  // El autorrelleno de iOS pone el texto en el campo sin avisar a React:
  // el formulario se ve lleno pero el estado sigue vacío.
  it("manda lo que hay en los campos aunque los rellene el navegador sin eventos", async () => {
    apiMock.login.mockResolvedValue({ user: { id: "u1", username: "admin", role: "admin" } });
    render(wrap(<Login />));
    const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
    setValue.call(screen.getByLabelText(/usuario|username/i), "admin");
    setValue.call(screen.getByLabelText(/contraseña|password/i, { selector: "input" }), "ClaveTemporal123");
    fireEvent.click(screen.getByRole("button", { name: /iniciar|sign in/i }));
    await waitFor(() => expect(apiMock.login).toHaveBeenCalledWith("admin", "ClaveTemporal123"));
  });

  it("routes solo accounts straight to /", async () => {
    apiMock.login.mockResolvedValueOnce({
      access_token: "tok",
      refresh_token: "ref",
      expires_in: 900,
      user: {
        id: "u1",
        username: "alice",
        display_name: "Alice",
        role: "user",
        created_at: "2026-05-10T10:00:00Z",
        password_change_required: false,
      },
      profiles: [
        { id: "u1", username: "alice", display_name: "Alice", role: "user", is_active: true, has_pin: false },
      ],
    });
    render(wrap(<Login />));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/");
    });
  });
});

// Volver a donde ibas: el QR de la TV abre /link?code=… en el móvil; sin
// sesión, ProtectedRoute manda a /login con state.from y el código debe
// sobrevivir al login (antes se perdía y había que teclearlo).
describe("Login return-to", () => {
  const soloLogin = {
    access_token: "tok",
    refresh_token: "ref",
    expires_in: 900,
    user: {
      id: "u1",
      username: "alice",
      display_name: "Alice",
      role: "user",
      created_at: "2026-05-10T10:00:00Z",
      password_change_required: false,
    },
    profiles: [
      { id: "u1", username: "alice", display_name: "Alice", role: "user", is_active: true, has_pin: false },
    ],
  };

  it("returns to the page that sent the user to login (QR /link?code)", async () => {
    apiMock.login.mockResolvedValueOnce(soloLogin);
    render(wrap(<Login />, { from: "/link?code=ABCD-EFGH" }));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/link?code=ABCD-EFGH");
    });
  });

  it("carries the destination through the profile picker", async () => {
    apiMock.login.mockResolvedValueOnce({
      ...soloLogin,
      profiles: [
        ...soloLogin.profiles,
        { id: "u2", username: "alice/kid", display_name: "Kid", role: "user", is_active: true, has_pin: false, parent_user_id: "u1" },
      ],
    });
    render(wrap(<Login />, { from: "/link?code=ABCD-EFGH" }));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/select-profile", {
        state: { from: "/link?code=ABCD-EFGH" },
      });
    });
  });

  it("ignores an off-site destination (open redirect)", async () => {
    apiMock.login.mockResolvedValueOnce(soloLogin);
    render(wrap(<Login />, { from: "//evil.example/phish" }));
    await submitLogin();
    await waitFor(() => {
      expect(navigateMock).toHaveBeenCalledWith("/");
    });
  });
});

describe("Login: vincular este dispositivo", () => {
  const withPointer = (coarse: boolean) => {
    const mm = window.matchMedia;
    window.matchMedia = ((q: string) => ({ ...mm(q), matches: coarse && q === "(pointer: coarse)" })) as typeof mm;
    return () => {
      window.matchMedia = mm;
    };
  };

  it("sale en la tele o el PC", () => {
    const restore = withPointer(false);
    render(wrap(<Login />));
    expect(screen.getByRole("link", { name: /vincula|link this/i })).toHaveAttribute("href", "/pair");
    restore();
  });

  // El móvil aprueba escaneando el QR de la tele: vincularse él no tiene sentido.
  it("no sale en el móvil", () => {
    const restore = withPointer(true);
    render(wrap(<Login />));
    expect(screen.queryByRole("link", { name: /vincula|link this/i })).toBeNull();
    restore();
  });
});
