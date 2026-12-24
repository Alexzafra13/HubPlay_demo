import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import type { AdminStreamSession } from "@/api/types";
import "@/i18n";
import { NowPlayingPanel } from "./NowPlayingPanel";

const MINUTE = 600_000_000;
const base = { user_id: "u1", username: "ana", display_name: "Ana", started_at: "2026-01-01T20:00:00Z" };

function show(sessions: AdminStreamSession[]) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <NowPlayingPanel sessions={sessions} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("NowPlayingPanel", () => {
  it("solo deja cortar lo que tiene un proceso detrás", async () => {
    const kill = vi.spyOn(api, "killAdminStreamSession").mockResolvedValue(undefined);
    show([
      { ...base, session_id: "k1", kind: "item", item_id: "a", item_title: "Norte", method: "Transcode" },
      { ...base, kind: "item", item_id: "b", item_title: "Cobre", method: "DirectPlay" },
      { ...base, kind: "channel", item_id: "c", item_title: "La 1", method: "DirectPlay" },
    ]);
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(1);
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(kill).toHaveBeenCalledWith("k1"));
  });

  it("enseña por dónde va cuando se sabe", () => {
    show([
      { ...base, kind: "item", item_id: "a", item_title: "Norte", position_ticks: 30 * MINUTE, duration_ticks: 90 * MINUTE },
      { ...base, kind: "channel", item_id: "c", item_title: "La 1" },
    ]);
    const [film, channel] = screen.getAllByRole("listitem");
    expect(film).toHaveTextContent(/30 min/);
    expect(channel).not.toHaveTextContent(/min/);
  });

  it("nombra al servidor amigo en vez de enseñar su id", () => {
    show([{ user_id: "peer:123", started_at: base.started_at, session_id: "k", kind: "item", item_id: "a", item_title: "Norte" }]);
    expect(screen.queryByText(/peer:123/)).not.toBeInTheDocument();
  });
});
