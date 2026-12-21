import { describe, it, expect } from "vitest";
import type { StreamCandidate } from "@/api/types";
import { healthOf, recommend, sortForDownload, tierOf } from "./downloadChoice";

const c = (key: string, p: Partial<StreamCandidate>): StreamCandidate => ({
  key,
  addon: "Torrentio",
  label: key,
  web_ready: true,
  torrent: true,
  ...p,
});

describe("elegir qué descargar", () => {
  const uhd = c("uhd", { quality: { resolution: "2160p", hdr: "DV" }, seeders: 10, size: 40e9, audio_langs: ["spa"] });
  const fhdEs = c("fhdEs", { quality: { resolution: "1080p" }, seeders: 11, audio_langs: ["spa", "eng"] });
  const fhdEn = c("fhdEn", { quality: { resolution: "1080p" }, seeders: 214, audio_langs: ["eng"] });
  const cam = c("cam", { quality: { resolution: "1080p", source: "CAM" }, seeders: 500, audio_langs: ["spa"] });
  const dead = c("dead", { quality: { resolution: "1080p" }, seeders: 2, audio_langs: ["spa"] });

  it("recomienda la de tu idioma en 1080p con gente, no la grabación de cine ni la sin pares", () => {
    expect(recommend([uhd, fhdEs, fhdEn, cam, dead], "es")?.key).toBe("fhdEs");
    // Sin ninguna en tu idioma, la mejor en otro.
    expect(recommend([uhd, fhdEn], "fr")?.key).toBe("fhdEn");
    expect(recommend([cam, dead], "es")).toBeUndefined();
  });

  it("ordena por calidad y, dentro, por los que comparten; los enlaces al final", () => {
    const link = c("link", { torrent: false, quality: { resolution: "2160p" } });
    expect(sortForDownload([fhdEs, link, uhd, fhdEn]).map((x) => x.key)).toEqual(["uhd", "fhdEn", "fhdEs", "link"]);
  });

  it("calidad y velocidad", () => {
    expect(tierOf(c("x", {}))).toBe("sd");
    expect([healthOf(214), healthOf(20), healthOf(7), healthOf(1)]).toEqual(["fast", "good", "ok", "slow"]);
  });
});
