import type { TFunction } from "i18next";
import { describe, it, expect } from "vitest";
import {
  EMPTY_SOURCE_FIELDS,
  formFieldsKey,
  makeInitialLiveTvFormState,
  parseXtreamURL,
  resolveLiveTvForm,
  resolveSource,
} from "./liveTvFormState";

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
      source: { m3u_url: "https://tdt/tv.m3u8" },
      epg_url: "https://tdt/TV.xml.gz",
    });
  });

  it("una guía escrita a mano manda sobre la de la lista", () => {
    const r = resolveLiveTvForm({ ...spain, epgURL: "https://mia/epg.xml" }, t);
    expect(r.ok && r.payload.epg_url).toBe("https://mia/epg.xml");
  });

  it("el idioma marcado para una lista propia no se manda con una pública", () => {
    const own = { ...spain, languageFilter: ["es"], m3uURL: "http://x/l.m3u" };
    const pub = resolveLiveTvForm(own, t);
    expect(pub.ok && pub.payload.language_filter).toBeUndefined();
    const mine = resolveLiveTvForm({ ...own, liveSource: "m3u" }, t);
    expect(mine.ok && mine.payload.language_filter).toEqual(["es"]);
  });

  it("sin listas del país cae en iptv-org", () => {
    const r = resolveLiveTvForm({ ...makeInitialLiveTvFormState(), country: "fr" }, t);
    expect(r.ok && r.payload).toMatchObject({
      source: { m3u_url: "https://iptv-org.github.io/iptv/countries/fr.m3u" },
      epg_url: undefined,
    });
  });
});

describe("resolveSource", () => {
  const t = ((k: string) => k) as unknown as TFunction;
  const xtream = { ...EMPTY_SOURCE_FIELDS, baseURL: "http://tv:8080", username: "pepe", password: "x" };

  it("cada tipo envía solo sus campos", () => {
    const all = { ...xtream, m3uURL: "http://x/l.m3u", tunerURL: "http://192.168.1.5:9995" };
    expect(resolveSource("m3u", all, t)).toEqual({
      ok: true,
      source: { source_type: "m3u", m3u_url: "http://x/l.m3u" },
    });
    expect(resolveSource("hdhomerun", all, t)).toEqual({
      ok: true,
      source: { source_type: "hdhomerun", tuner_url: "http://192.168.1.5:9995" },
    });
    expect(resolveSource("xtream", all, t)).toEqual({
      ok: true,
      source: {
        source_type: "xtream",
        base_url: "http://tv:8080",
        username: "pepe",
        password: "x",
        xtream_format: "api",
        xtream_vod: true,
      },
    });
  });

  it("la contraseña es obligatoria al crear y opcional al editar", () => {
    const sin = { ...xtream, password: "" };
    expect(resolveSource("xtream", sin, t).ok).toBe(false);
    const r = resolveSource("xtream", sin, t, "xtream");
    expect(r.ok && r.source.password).toBe(undefined);
    expect(r.ok).toBe(true);
  });

  it("el archivo es obligatorio salvo si ya hay uno guardado", () => {
    const state = { ...EMPTY_SOURCE_FIELDS, m3uFile: null };
    expect(resolveSource("m3u_file", state, t).ok).toBe(false);
    expect(resolveSource("m3u_file", state, t, "m3u").ok).toBe(false);
    expect(resolveSource("m3u_file", state, t, "m3u_file").ok).toBe(true);
    const file = new File(["#EXTM3U"], "l.m3u");
    expect(resolveSource("m3u_file", { ...state, m3uFile: file }, t)).toEqual({
      ok: true,
      source: { source_type: "m3u_file" },
      playlist: file,
    });
  });

  it("al editar, un User-Agent vacío borra el guardado", () => {
    const state = { ...EMPTY_SOURCE_FIELDS, m3uURL: "http://x/l.m3u" };
    const r = resolveSource("m3u", state, t, "m3u");
    expect(r.ok && r.source.user_agent).toBe("");
  });

  it("reparte la URL completa de una cuenta Xtream", () => {
    expect(parseXtreamURL("http://tv:8080/get.php?username=pepe&password=a%2Fb&type=m3u_plus")).toEqual({
      baseURL: "http://tv:8080",
      username: "pepe",
      password: "a/b",
    });
    expect(parseXtreamURL("http://tv:8080")).toBeNull();
  });
});
