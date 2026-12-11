import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { NowList } from "./NowList";
import type { Channel, EPGProgram } from "@/api/types";

const NOW = new Date("2026-04-24T12:00:00").getTime();

function channel(id: string, number: number): Channel {
  return {
    id,
    library_id: "lib1",
    name: `Canal ${id}`,
    number,
    group: null,
    group_name: null,
    category: "general",
    logo_initials: id.toUpperCase(),
    logo_bg: "#d22",
    logo_fg: "#fff",
    logo_url: null,
    stream_url: `http://stream/${id}`,
    language: "",
    country: "",
    is_active: true,
  };
}

function program(id: string, channelId: string, startMin: number, durMin: number): EPGProgram {
  const start = NOW + startMin * 60_000;
  return {
    id,
    channel_id: channelId,
    title: `Programa ${id}`,
    description: "",
    category: "",
    icon_url: "",
    start_time: new Date(start).toISOString(),
    end_time: new Date(start + durMin * 60_000).toISOString(),
  };
}

describe("NowList", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
  });
  afterEach(() => vi.useRealTimers());

  const a = channel("a", 1);
  const b = channel("b", 2);
  const schedule = {
    a: [program("p1", "a", -30, 60), program("p2", "a", 30, 30)],
  };

  it("enseña lo que echa, lo que queda y lo siguiente; sin guía, el aviso", () => {
    render(<NowList channels={[a, b]} scheduleByChannel={schedule} onPlay={vi.fn()} onInfo={vi.fn()} />);
    expect(screen.getByText("Programa p1")).toBeInTheDocument();
    expect(screen.getByText(/Queda 30 min|30/)).toBeInTheDocument();
    expect(screen.getByText("Programa p2")).toBeInTheDocument();
    expect(screen.getByText("12:30")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "2. Canal b" })).toHaveTextContent(/Sin info de gu/i);
  });

  it("tocar la tarjeta pone el canal; la i abre la ficha del programa", () => {
    const onPlay = vi.fn();
    const onInfo = vi.fn();
    render(<NowList channels={[a, b]} scheduleByChannel={schedule} onPlay={onPlay} onInfo={onInfo} />);
    fireEvent.click(screen.getByRole("button", { name: "1. Canal a, Programa p1" }));
    expect(onPlay).toHaveBeenCalledWith(a);
    fireEvent.click(screen.getByRole("button", { name: /^(Más información|More info).*Programa p1/i }));
    expect(onInfo).toHaveBeenCalledWith(a, schedule.a[0]);
    // Sin programa no hay ficha que abrir.
    expect(screen.getAllByRole("button", { name: /^(Más información|More info)/i })).toHaveLength(1);
  });

  it("marca el canal que suena", () => {
    render(<NowList channels={[a, b]} scheduleByChannel={schedule} activeChannelId="b" onPlay={vi.fn()} onInfo={vi.fn()} />);
    expect(screen.getByRole("button", { name: "2. Canal b" })).toHaveAttribute("aria-current", "true");
  });
});
