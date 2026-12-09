import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import "@/i18n";
import { api } from "@/api/client";
import PairThisDevice from "./PairThisDevice";

// Como el servidor: al conectar con el código ya aprobado, el stream
// manda un evento sintético "approved".
let approvedOnServer = false;

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  listeners = new Map<string, Set<() => void>>();
  onerror: (() => void) | null = null;
  constructor() {
    FakeEventSource.instances.push(this);
    if (approvedOnServer) queueMicrotask(() => this.emit("approved"));
  }
  addEventListener(type: string, h: () => void) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set());
    this.listeners.get(type)!.add(h);
  }
  removeEventListener(type: string, h: () => void) {
    this.listeners.get(type)?.delete(h);
  }
  close() {}
  emit(type: string) {
    this.listeners.get(type)?.forEach((h) => h());
  }
}

beforeEach(() => {
  approvedOnServer = false;
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource);
  vi.spyOn(api, "startDeviceCode").mockResolvedValue({
    device_code: "dev-1",
    user_code: "ABCD-EFGH",
    verification_url: "http://x/link",
    verification_uri_complete: "http://x/link?code=ABCD-EFGH",
    expires_in: 600,
    interval: 5,
  } as never);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("PairThisDevice", () => {
  // poll (useMutation) cambia de identidad al pasar a "pending" y estaba
  // en las deps del efecto del SSE: se abría otro stream, su "approved"
  // sintético lanzaba un segundo poll (código ya consumido) y la tele
  // se quedaba en error aunque ya tenía sesión.
  it("al aprobar hace un solo poll y entra en la app", async () => {
    let resolvePoll!: (v: unknown) => void;
    const poll = vi
      .spyOn(api, "pollDeviceCode")
      .mockImplementationOnce(() => new Promise((r) => (resolvePoll = r)) as never)
      .mockRejectedValue(new Error("code already consumed"));

    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={["/pair"]}>
          <Routes>
            <Route path="/pair" element={<PairThisDevice />} />
            <Route path="/" element={<p>home</p>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));

    approvedOnServer = true;
    await act(async () => FakeEventSource.instances[0].emit("approved"));
    await waitFor(() => expect(poll).toHaveBeenCalled());
    await act(async () => resolvePoll({ access_token: "a", refresh_token: "r", expires_at: "" }));

    expect(await screen.findByText("home")).toBeTruthy();
    expect(poll).toHaveBeenCalledOnce();
    expect(FakeEventSource.instances).toHaveLength(1);
  });
});
