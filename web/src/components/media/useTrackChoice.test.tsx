import { describe, it, expect, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";
import type { MediaStream } from "@/api/types";
import { useTrackChoice } from "./useTrackChoice";

vi.mock("@/api/client", () => ({ api: { getMyPreferences: vi.fn().mockResolvedValue({}) } }));

const wrapper = ({ children }: { children: React.ReactNode }) => (
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{children}</QueryClientProvider>
);

describe("useTrackChoice", () => {
  it("sin idioma elegido en Ajustes, el audio por defecto es el de la app, no el del fichero", async () => {
    await i18n.changeLanguage("es");
    const streams = [
      { type: "video", index: 0, codec: "h264" },
      { type: "audio", index: 1, codec: "ac3", language: "eng", is_default: true },
      { type: "audio", index: 2, codec: "ac3", language: "spa", title: "Castellano" },
    ] as unknown as MediaStream[];
    const { result } = renderHook(() => useTrackChoice(streams), { wrapper });
    expect(result.current.audioValue).toBe("1");
  });
});
