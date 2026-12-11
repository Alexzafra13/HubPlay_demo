// ChannelPresetBar — country "standard order" (La 1 → 1, La 2 → 2…).
// Locks: best-matching preset pre-selected, apply hits the endpoint with
// the chosen code, the summary lists placed + missing channels, and a
// no-match result is reported without re-seeding the editor.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const apiMock = vi.hoisted(() => ({
  getChannelOrderPresets: vi.fn(),
  applyChannelOrderPreset: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));

import { ChannelPresetBar } from "./ChannelPresetBar";

function renderBar(onApplied = vi.fn()) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ChannelPresetBar libraryId="lib-1" onApplied={onApplied} />
    </QueryClientProvider>,
  );
  return onApplied;
}

const presets = [
  { code: "es", name: "España (TDT)", slots: 26, matched: [{ number: 1 }, { number: 2 }], missing: [], applied: false },
  { code: "pt", name: "Portugal (TDT)", slots: 6, matched: [], missing: [], applied: false },
];

beforeEach(() => {
  apiMock.getChannelOrderPresets.mockReset();
  apiMock.applyChannelOrderPreset.mockReset();
  apiMock.getChannelOrderPresets.mockResolvedValue(presets);
  vi.spyOn(window, "confirm").mockReturnValue(true);
});

describe("ChannelPresetBar", () => {
  it("pre-selects the best matching preset and applies it", async () => {
    apiMock.applyChannelOrderPreset.mockResolvedValue({
      code: "es",
      name: "España (TDT)",
      slots: 26,
      matched: [
        { number: 1, label: "La 1", channel_id: "a", channel_name: "La 1" },
        { number: 2, label: "La 2", channel_id: "b", channel_name: "La 2" },
      ],
      missing: ["Antena 3", "Cuatro"],
      applied: true,
    });
    const onApplied = renderBar();

    const select = await screen.findByRole("button", { name: /país del orden|standard order/i });
    expect(select).toHaveTextContent("España (TDT)");

    fireEvent.click(screen.getByRole("button", { name: /aplicar|apply/i }));

    await waitFor(() => {
      expect(apiMock.applyChannelOrderPreset).toHaveBeenCalledWith("lib-1", "es");
    });
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
    const status = await screen.findByRole("status");
    expect(status.textContent).toMatch(/2/);
    expect(status.textContent).toMatch(/Antena 3, Cuatro/);
  });

  it("reports a no-match result without re-seeding", async () => {
    apiMock.applyChannelOrderPreset.mockResolvedValue({
      code: "pt", name: "Portugal (TDT)", slots: 6, matched: [], missing: [], applied: false,
    });
    const onApplied = renderBar();

    fireEvent.click(await screen.findByRole("button", { name: /país del orden|standard order/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Portugal/ }));
    fireEvent.click(screen.getByRole("button", { name: /aplicar|apply/i }));

    await waitFor(() => {
      expect(apiMock.applyChannelOrderPreset).toHaveBeenCalledWith("lib-1", "pt");
    });
    expect(await screen.findByRole("status")).toHaveTextContent(/Portugal/);
    expect(onApplied).not.toHaveBeenCalled();
  });

  it("does nothing when the admin cancels the confirmation", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(false);
    renderBar();
    await screen.findByRole("button", { name: /país del orden|standard order/i });
    fireEvent.click(screen.getByRole("button", { name: /aplicar|apply/i }));
    expect(apiMock.applyChannelOrderPreset).not.toHaveBeenCalled();
  });
});
