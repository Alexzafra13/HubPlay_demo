import { describe, expect, it } from "vitest";
import type { CollectionItem } from "@/api/types";
import { formatRuntime, sagaTarget, toMediaItem, yearRange } from "./collectionInfo";

const m = (id: string, extra: Partial<CollectionItem> = {}): CollectionItem => ({ id, type: "movie", title: id, ...extra });

describe("sagaTarget", () => {
  it("la que va a medias gana", () => {
    const t = sagaTarget([m("a", { played: true }), m("b"), m("c", { position_ticks: 10 })]);
    expect(t).toEqual({ item: expect.objectContaining({ id: "c" }), kind: "continue" });
  });
  it("si no, la primera sin ver tras las vistas", () => {
    expect(sagaTarget([m("a", { played: true }), m("b"), m("c")])).toMatchObject({ item: { id: "b" }, kind: "next" });
  });
  it("nada visto o todo visto: desde la primera", () => {
    expect(sagaTarget([m("a"), m("b")])).toMatchObject({ item: { id: "a" }, kind: "start" });
    expect(sagaTarget([m("a", { played: true }), m("b", { played: true })])).toMatchObject({ item: { id: "a" }, kind: "start" });
    expect(sagaTarget([])).toBeNull();
  });
});

describe("yearRange y formatRuntime", () => {
  it("rango de años", () => {
    expect(yearRange([m("a", { year: 2025 }), m("b", { year: 1996 }), m("c")])).toBe("1996 – 2025");
    expect(yearRange([m("a", { year: 2000 })])).toBe("2000");
    expect(yearRange([m("a")])).toBeNull();
  });
  it("duración", () => {
    expect(formatRuntime(87 * 60 * 10_000_000)).toBe("1h 27m");
    expect(formatRuntime(45 * 60 * 10_000_000)).toBe("45m");
    expect(formatRuntime(0)).toBeNull();
  });
});

describe("toMediaItem", () => {
  it("lleva el visto y el progreso a la tarjeta", () => {
    const card = toMediaItem(m("a", { duration_ticks: 200, position_ticks: 50, year: 1996 }));
    expect(card.user_data?.progress.percentage).toBe(25);
    expect(card.user_data?.played).toBe(false);
    expect(toMediaItem(m("b", { played: true })).user_data?.played).toBe(true);
  });
});
