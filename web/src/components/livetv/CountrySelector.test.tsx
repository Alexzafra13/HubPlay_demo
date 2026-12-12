import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const mutate = vi.fn();
vi.mock("@/api/hooks", () => ({
  queryKeys: { libraries: ["libraries"] },
  usePublicCountries: () => ({
    isLoading: false,
    data: [
      {
        code: "es",
        name: "Spain",
        flag: "ES",
        sources: [
          { id: "tdtchannels", name: "TDTChannels", description: "Emisiones oficiales" },
          { id: "iptv-org", name: "iptv-org", description: "Lista mundial" },
        ],
      },
      { code: "fr", name: "France", flag: "FR", sources: [{ id: "iptv-org", name: "iptv-org", description: "" }] },
    ],
  }),
  useImportPublicIPTV: () => ({ mutate, isPending: false, isError: false, isSuccess: false }),
}));
vi.mock("./detectCountry", () => ({ detectCountryCode: () => "es" }));

import { CountrySelector } from "./CountrySelector";

function renderIt() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <CountrySelector hasLibrary={false} />
    </QueryClientProvider>,
  );
}

describe("CountrySelector", () => {
  it("en España importa TDTChannels por defecto y deja elegir iptv-org", () => {
    renderIt();
    const tdt = screen.getByRole("radio", { name: /TDTChannels/ });
    expect(tdt).toHaveAttribute("aria-checked", "true");
    const importBtn = screen.getByRole("button", { name: /Importar canales|Import channels/i });
    fireEvent.click(importBtn);
    expect(mutate.mock.calls.at(-1)![0]).toEqual({ country: "es", source: "tdtchannels" });

    fireEvent.click(screen.getByRole("radio", { name: /iptv-org/ }));
    fireEvent.click(importBtn);
    expect(mutate.mock.calls.at(-1)![0]).toEqual({ country: "es", source: "iptv-org" });
  });

  it("con una sola lista no pregunta", () => {
    renderIt();
    fireEvent.click(screen.getByRole("button", { name: /France/ }));
    expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Importar canales|Import channels/i }));
    expect(mutate.mock.calls.at(-1)![0]).toEqual({ country: "fr", source: "iptv-org" });
  });
});
