import { describe, it, expect, vi } from "vitest";
import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";
import { makeInitialLiveTvFormState } from "./liveTvFormState";

vi.mock("@/api/hooks", () => ({
  usePublicCountries: () => ({
    isLoading: false,
    data: [
      {
        code: "es",
        name: "Spain",
        flag: "ES",
        sources: [
          { id: "tdtchannels", name: "TDTChannels", description: "", m3u_url: "https://tdt/tv.m3u8", epg_url: "https://tdt/TV.xml.gz" },
          { id: "iptv-org", name: "iptv-org", description: "", m3u_url: "https://iptv-org/es.m3u" },
        ],
      },
    ],
  }),
}));

import { LiveTvFormFields } from "./LiveTvFormFields";

function Harness() {
  const [v, setV] = useState(makeInitialLiveTvFormState);
  return (
    <>
      <LiveTvFormFields value={v} onChange={setV} showPreflight={false} />
      <output data-testid="state">{JSON.stringify(v)}</output>
    </>
  );
}

const state = () => JSON.parse(screen.getByTestId("state").textContent ?? "{}");

describe("LiveTvFormFields", () => {
  it("al elegir España propone TDTChannels con su guía y deja cambiar a iptv-org", () => {
    render(<Harness />);
    fireEvent.change(screen.getByLabelText(/^País/), { target: { value: "es" } });
    expect(screen.getByRole("radio", { name: /TDTChannels/ })).toHaveAttribute("aria-checked", "true");
    expect(state()).toMatchObject({ listM3U: "https://tdt/tv.m3u8", listEPG: "https://tdt/TV.xml.gz" });

    fireEvent.click(screen.getByRole("radio", { name: /iptv-org/ }));
    expect(state()).toMatchObject({ listSource: "iptv-org", listM3U: "https://iptv-org/es.m3u", listEPG: "" });
  });
});
