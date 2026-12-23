import type { ReactElement, ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { vi } from "vitest";
import { api } from "@/api/client";
import type { EPGProgram } from "@/api/types";

/** Hace de servidor de la guía: programas de una hora en punto, salvo en los
 *  canales de `without`. Devuelve el espía con las peticiones hechas. */
export function mockGuide({ without = [] as string[] } = {}) {
  const HOUR = 3_600_000;
  return vi.spyOn(api, "getBulkSchedule").mockImplementation(async (ids, from, to) => {
    const guide: Record<string, EPGProgram[]> = {};
    for (const id of ids) {
      if (without.includes(id)) continue;
      guide[id] = [];
      for (let t = Date.parse(from) - HOUR / 2; t < Date.parse(to); t += HOUR) {
        guide[id].push({
          id: `${id}@${t}`,
          channel_id: id,
          title: `${id} a las ${new Date(t).getUTCHours()}`,
          description: "",
          category: "",
          icon_url: "",
          start_time: new Date(t).toISOString(),
          end_time: new Date(t + HOUR).toISOString(),
        });
      }
    }
    return guide;
  });
}

export function withQueries({ retry = 0 } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry } } });
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

export const renderWithQueries = (ui: ReactElement) => render(ui, { wrapper: withQueries() });
