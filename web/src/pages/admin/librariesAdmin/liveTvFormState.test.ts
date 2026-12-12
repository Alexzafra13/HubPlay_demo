import type { TFunction } from "i18next";
import { describe, it, expect } from "vitest";
import { formFieldsKey, makeInitialLiveTvFormState, resolveLiveTvForm } from "./liveTvFormState";

describe("formFieldsKey", () => {
  it("cambia al editar un campo de TV en directo", () => {
    const base = makeInitialLiveTvFormState();
    const edited = { ...base, m3uURL: "http://x/list.m3u" };
    expect(formFieldsKey("n", "", "livetv", edited)).not.toBe(
      formFieldsKey("n", "", "livetv", base),
    );
  });
});

describe("resolveLiveTvForm", () => {
  const t = ((k: string) => k) as unknown as TFunction;
  const spain = {
    ...makeInitialLiveTvFormState(),
    country: "es",
    listSource: "tdtchannels",
    listM3U: "https://tdt/tv.m3u8",
    listEPG: "https://tdt/TV.xml.gz",
  };

  it("usa la lista elegida del país y su guía", () => {
    const r = resolveLiveTvForm(spain, t);
    expect(r.ok && r.payload).toMatchObject({
      m3u_url: "https://tdt/tv.m3u8",
      epg_url: "https://tdt/TV.xml.gz",
    });
  });

  it("una guía escrita a mano manda sobre la de la lista", () => {
    const r = resolveLiveTvForm({ ...spain, epgURL: "https://mia/epg.xml" }, t);
    expect(r.ok && r.payload.epg_url).toBe("https://mia/epg.xml");
  });

  it("sin listas del país cae en iptv-org", () => {
    const r = resolveLiveTvForm({ ...makeInitialLiveTvFormState(), country: "fr" }, t);
    expect(r.ok && r.payload).toMatchObject({
      m3u_url: "https://iptv-org.github.io/iptv/countries/fr.m3u",
      epg_url: undefined,
    });
  });
});
