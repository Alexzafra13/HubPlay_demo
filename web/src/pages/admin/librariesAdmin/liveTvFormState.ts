// State + pure helpers for the livetv subform. Kept in a `.ts`
// sibling of `LiveTvFormFields.tsx` so the component file only
// exports React components — react-refresh / Fast Refresh only
// kicks in when that invariant holds.

import type { TFunction } from "i18next";
import type { IPTVSource, IPTVSourceType, XtreamFormat } from "@/api/types";
import { IPTV_ORG_PATH_BY_KIND, type LiveKind, type LiveSource } from "./constants";

/** Datos de una fuente propia; cada tipo usa los suyos. */
export type SourceFieldsState = {
  m3uURL: string;
  baseURL: string;
  username: string;
  password: string;
  xtreamFormat: XtreamFormat;
  /** También las películas y series de la cuenta. */
  xtreamVOD: boolean;
  tunerURL: string;
  /** Archivo elegido; se sube después de guardar la biblioteca. */
  m3uFile: File | null;
  userAgent: string;
};

export const EMPTY_SOURCE_FIELDS: SourceFieldsState = {
  m3uURL: "",
  baseURL: "",
  username: "",
  password: "",
  xtreamFormat: "api",
  xtreamVOD: true,
  tunerURL: "",
  m3uFile: null,
  userAgent: "",
};

export type LiveTvFormState = SourceFieldsState & {
  liveSource: LiveSource;
  liveKind: LiveKind;
  liveFilter: string;
  country: string;
  /** Lista elegida del país (TDTChannels, iptv-org…) y sus URLs; vacío
   *  si el país no ofrece listas y se usa la de iptv-org. */
  listSource: string;
  listM3U: string;
  listEPG: string;
  livePick: string;
  epgURL: string;
  languageFilter: string[];
  tlsInsecure: boolean;
};

export function makeInitialLiveTvFormState(): LiveTvFormState {
  return {
    liveSource: "public",
    liveKind: "country",
    liveFilter: "",
    country: "",
    listSource: "",
    listM3U: "",
    listEPG: "",
    livePick: "",
    ...EMPTY_SOURCE_FIELDS,
    epgURL: "",
    languageFilter: [],
    tlsInsecure: false,
  };
}

type LiveTvFormPayload = {
  source: IPTVSource;
  playlist?: File;
  epg_url?: string;
  language_filter?: string[];
  tls_insecure?: boolean;
};

export type LiveTvFormResolved =
  | { ok: true; payload: LiveTvFormPayload }
  | { ok: false; error: string };

// Validates the URL shape used by both M3U and EPG fields. Mirrors
// the backend's validateHTTPURL guard — keeps the inline form error
// in sync with what would otherwise come back as a 400 from
// /admin/libraries or /admin/users/{id}/iptv-libraries.
function isHTTPURL(raw: string): boolean {
  const s = raw.trim();
  if (!s) return false;
  try {
    const u = new URL(s);
    return u.protocol === "http:" || u.protocol === "https:";
  } catch {
    return false;
  }
}

/** Quien tiene una cuenta Xtream suele tener la URL entera
 *  (…/get.php?username=…&password=…): se reparte en sus campos. */
export function parseXtreamURL(raw: string): Partial<SourceFieldsState> | null {
  try {
    const u = new URL(raw.trim());
    const username = u.searchParams.get("username");
    const password = u.searchParams.get("password");
    if (!username || !password) return null;
    return {
      baseURL: u.origin + u.pathname.replace(/\/[^/]*\.php$/, "").replace(/\/$/, ""),
      username,
      password,
    };
  } catch {
    return null;
  }
}

/** Una lista M3U empieza por #EXTM3U, pero hay quien lo omite: lo que no
 *  puede faltar son las entradas. */
export async function looksLikeM3U(file: File): Promise<boolean> {
  return (await file.slice(0, 256 * 1024).text()).includes("#EXTINF");
}

/** Valida los campos del tipo elegido. `saved` es el tipo de la biblioteca
 *  que se edita: si no cambia, valen la contraseña y el archivo guardados. */
export function resolveSource(
  type: IPTVSourceType,
  state: SourceFieldsState,
  t: TFunction,
  saved?: IPTVSourceType,
): { ok: true; source: IPTVSource; playlist?: File } | { ok: false; error: string } {
  const fail = (key: string, defaultValue: string) => ({
    ok: false as const,
    error: t(`admin.libraries.errors.${key}`, { defaultValue }),
  });

  // Al editar va aunque esté vacío, para poder borrarlo.
  const user_agent = state.userAgent.trim() || (saved ? "" : undefined);

  if (type === "m3u_file") {
    if (!state.m3uFile && saved !== type) return fail("fileRequired", "Elige el archivo M3U.");
    return {
      ok: true,
      source: { source_type: type, user_agent },
      playlist: state.m3uFile ?? undefined,
    };
  }

  if (type === "m3u") {
    if (!state.m3uURL.trim()) return fail("m3uRequired", "La URL del M3U es obligatoria.");
    if (!isHTTPURL(state.m3uURL))
      return fail("m3uInvalid", "La URL del M3U debe empezar por http:// o https://.");
    return { ok: true, source: { source_type: type, m3u_url: state.m3uURL.trim(), user_agent } };
  }

  if (type === "hdhomerun") {
    if (!isHTTPURL(state.tunerURL))
      return fail("tunerInvalid", "Escribe la dirección del sintonizador, con http://.");
    return { ok: true, source: { source_type: type, tuner_url: state.tunerURL.trim() } };
  }

  if (!isHTTPURL(state.baseURL))
    return fail("baseInvalid", "Escribe la dirección del servidor, con http:// o https://.");
  if (!state.username.trim() || (saved !== type && !state.password.trim()))
    return fail("credentialsRequired", "Escribe el usuario y la contraseña.");
  return {
    ok: true,
    source: {
      source_type: type,
      base_url: state.baseURL.trim(),
      username: state.username.trim(),
      password: state.password.trim() || undefined,
      xtream_format: state.xtreamFormat,
      xtream_vod: state.xtreamVOD,
      user_agent,
    },
  };
}

// Resolves the controlled state into the payload the API expects, or
// returns a localized error message ready to feed into a form-level
// alert. Pure function so callers can wire it into their own submit
// handler without coupling to mutation lifecycle.
export function resolveLiveTvForm(
  state: LiveTvFormState,
  t: TFunction,
): LiveTvFormResolved {
  let source: IPTVSource;
  let playlist: File | undefined;
  let listEPG = "";
  if (state.liveSource === "public") {
    const pick = state.liveKind === "country" ? state.country : state.livePick;
    if (!pick) {
      return {
        ok: false,
        error: t("admin.libraries.errors.livePickRequired", {
          defaultValue:
            "Selecciona un país, categoría, idioma o región para la lista pública.",
        }),
      };
    }
    if (state.liveKind === "country" && state.listM3U) {
      source = { source_type: "m3u", m3u_url: state.listM3U };
      listEPG = state.listEPG;
    } else {
      source = {
        source_type: "m3u",
        m3u_url: `https://iptv-org.github.io/iptv/${IPTV_ORG_PATH_BY_KIND[state.liveKind]}/${pick}.m3u`,
      };
    }
  } else {
    const resolved = resolveSource(state.liveSource, state, t);
    if (!resolved.ok) return resolved;
    source = resolved.source;
    playlist = resolved.playlist;
  }

  // Una guía escrita a mano manda sobre la de la lista.
  const epg = state.epgURL.trim() || listEPG;
  if (epg && !isHTTPURL(epg)) {
    return {
      ok: false,
      error: t("admin.libraries.errors.epgInvalid", {
        defaultValue: "La URL del EPG debe empezar por http:// o https://.",
      }),
    };
  }

  return {
    ok: true,
    payload: {
      source,
      playlist,
      epg_url: epg || undefined,
      language_filter:
        state.liveSource !== "public" && state.languageFilter.length > 0
          ? state.languageFilter
          : undefined,
      tls_insecure: state.tlsInsecure || undefined,
    },
  };
}

// formFieldsKey cambia con cualquier campo del alta, los de TV en directo
// incluidos: al cambiar se borra el error de validación anterior.
export function formFieldsKey(
  name: string,
  path: string,
  type: string,
  live: LiveTvFormState,
): string {
  return JSON.stringify([name, path, type, live]);
}
