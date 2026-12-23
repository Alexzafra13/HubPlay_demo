import { describe, it, expect, vi, beforeAll } from "vitest";
import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import i18n from "@/i18n";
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

beforeAll(() => i18n.changeLanguage("es"));

describe("LiveTvFormFields", () => {
  it("al elegir España propone TDTChannels con su guía y deja cambiar a iptv-org", () => {
    render(<Harness />);
    fireEvent.change(screen.getByLabelText(/^País/), { target: { value: "es" } });
    expect(screen.getByRole("radio", { name: /TDTChannels/ })).toHaveAttribute("aria-checked", "true");
    expect(state()).toMatchObject({ listM3U: "https://tdt/tv.m3u8", listEPG: "https://tdt/TV.xml.gz" });

    fireEvent.click(screen.getByRole("radio", { name: /iptv-org/ }));
    expect(state()).toMatchObject({ listSource: "iptv-org", listM3U: "https://iptv-org/es.m3u", listEPG: "" });
  });

  it("ofrece M3U, Xtream y HDHomeRun, cada uno con sus campos", () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole("tab", { name: "M3U" }));
    expect(screen.getByLabelText("URL M3U")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("tab", { name: "HDHomeRun" }));
    fireEvent.change(screen.getByLabelText("Dirección del sintonizador"), {
      target: { value: "http://192.168.1.5:9995" },
    });
    expect(state()).toMatchObject({ liveSource: "hdhomerun", tunerURL: "http://192.168.1.5:9995" });

    fireEvent.click(screen.getByRole("tab", { name: "Xtream Codes" }));
    expect(screen.queryByLabelText("URL M3U")).toBeNull();
    fireEvent.change(screen.getByLabelText("Servidor"), {
      target: { value: "http://tv:8080/get.php?username=pepe&password=clave&type=m3u_plus" },
    });
    expect(screen.getByLabelText("Servidor")).toHaveValue("http://tv:8080");
    expect(screen.getByLabelText("Usuario")).toHaveValue("pepe");
    expect(screen.getByLabelText("Contraseña")).toHaveValue("clave");
  });

  it("las listas públicas no preguntan otra vez el idioma; las propias sí", () => {
    render(<Harness />);
    expect(screen.queryByRole("button", { name: /Español/ })).toBeNull();
    fireEvent.click(screen.getByRole("tab", { name: "M3U" }));
    expect(screen.getByRole("button", { name: /Español/ })).toBeInTheDocument();
  });

  it("añadir otro idioma no envía el formulario de la biblioteca", () => {
    const onSubmit = vi.fn((e: { preventDefault: () => void }) => e.preventDefault());
    render(
      <form onSubmit={onSubmit}>
        <Harness />
      </form>,
    );
    fireEvent.click(screen.getByRole("tab", { name: "M3U" }));
    const code = screen.getByPlaceholderText(/zh/);
    fireEvent.change(code, { target: { value: "zh" } });
    fireEvent.click(screen.getByRole("button", { name: "Añadir" }));
    fireEvent.change(code, { target: { value: "ja" } });
    fireEvent.keyDown(code, { key: "Enter" });
    expect(state().languageFilter).toEqual(["ja", "zh"]);
    expect(onSubmit).not.toHaveBeenCalled();
  });
});
