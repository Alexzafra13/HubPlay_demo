// LiveTvFormFields — controlled subform with all the livetv-specific
// inputs of the admin "create library" flow: public lists or
// your own source (M3U, Xtream Codes, HDHomeRun), kind tabs (country /
// category / language / region), EPG URL, language allowlist, TLS-insecure toggle
// and the preflight probe button.
//
// Shared by the full-page admin form (LibraryNewPage) and by the
// "Personal IPTV list" shortcut modal in UsersAdmin so both surfaces
// offer the same options without two parallel implementations to
// keep in sync.
//
// Controlled by props: the parent owns the state. This keeps reset
// semantics, validation timing and submit wiring under the caller's
// control and lets the modal close-and-clear without juggling refs.
// State shape + the pure resolver live in `./liveTvFormState.ts` so
// this file only exports React components (Fast Refresh invariant).

import type { Dispatch, SetStateAction } from "react";
import { useTranslation } from "react-i18next";
import { Input } from "@/components/common";
import { usePublicCountries } from "@/api/hooks";
import type { PublicSource } from "@/api/types";
import { FilteredSelect } from "./FilteredSelect";
import { LanguageMultiSelect } from "./LanguageMultiSelect";
import { PreflightButton } from "./PreflightButton";
import { EpgField, SourceFields, SourceTabs } from "./SourceFields";
import { TLSInsecureToggle } from "./TLSInsecureToggle";
import {
  IPTV_ORG_CATEGORIES,
  IPTV_ORG_LANGUAGES,
  IPTV_ORG_REGIONS,
  SOURCE_OPTIONS,
} from "./constants";
import { resolveSource, type LiveTvFormState } from "./liveTvFormState";

interface Props {
  value: LiveTvFormState;
  onChange: Dispatch<SetStateAction<LiveTvFormState>>;
  /** Hide the preflight button when the parent doesn't have the
   *  vertical real estate for it (e.g. compact modal). Defaults to
   *  showing it. */
  showPreflight?: boolean;
}

export function LiveTvFormFields({
  value,
  onChange,
  showPreflight = true,
}: Props) {
  const { t } = useTranslation();
  const publicCountries = usePublicCountries({
    enabled: value.liveSource === "public",
  });

  function patch(p: Partial<LiveTvFormState>) {
    onChange((prev) => ({ ...prev, ...p }));
  }

  function listPatch(src: PublicSource | undefined): Partial<LiveTvFormState> {
    return {
      listSource: src?.id ?? "",
      listM3U: src?.m3u_url ?? "",
      listEPG: src?.epg_url ?? "",
    };
  }

  const countrySources =
    publicCountries.data?.find((c) => c.code === value.country)?.sources ?? [];

  const own = value.liveSource === "public" ? null : resolveSource(value.liveSource, value, t);

  return (
    <>
      <SourceTabs
        value={value.liveSource}
        options={[
          { value: "public", label: t("admin.libraries.livetvPublic", { defaultValue: "Pública" }) },
          ...SOURCE_OPTIONS,
        ]}
        onChange={(liveSource) => patch({ liveSource })}
      />

      {value.liveSource === "public" ? (
        <div className="flex flex-col gap-3">
          <div
            role="tablist"
            aria-label="Tipo de lista"
            className="grid grid-cols-4 gap-1 rounded-(--radius-md) border border-border bg-bg-surface p-1 text-xs"
          >
            {(
              [
                { k: "country", label: "País" },
                { k: "category", label: "Categoría" },
                { k: "language", label: "Idioma" },
                { k: "region", label: "Región" },
              ] as const
            ).map(({ k, label }) => (
              <button
                key={k}
                type="button"
                role="tab"
                aria-selected={value.liveKind === k}
                onClick={() =>
                  patch({
                    liveKind: k,
                    liveFilter: "",
                    country: "",
                    livePick: "",
                    ...listPatch(undefined),
                  })
                }
                className={[
                  "rounded-(--radius-sm) px-2 py-1 font-medium transition-colors",
                  value.liveKind === k
                    ? "bg-accent/15 text-accent"
                    : "text-text-secondary hover:text-text-primary",
                ].join(" ")}
              >
                {label}
              </button>
            ))}
          </div>

          <Input
            label={t("admin.libraries.searchList", {
              defaultValue: "Filtrar",
            })}
            placeholder={t("admin.libraries.searchListPlaceholder", {
              defaultValue: "Escribe para filtrar…",
            })}
            value={value.liveFilter}
            onChange={(e) => patch({ liveFilter: e.target.value })}
          />

          {value.liveKind === "country" ? (
            <FilteredSelect
              id="livetv-country"
              label={t("admin.libraries.country", { defaultValue: "País" })}
              value={value.country}
              // Al elegir país entra su lista por defecto (la primera).
              onChange={(v) =>
                patch({
                  country: v,
                  ...listPatch(
                    publicCountries.data?.find((c) => c.code === v)?.sources?.[0],
                  ),
                })
              }
              filter={value.liveFilter}
              loading={publicCountries.isLoading}
              options={(publicCountries.data ?? []).map((c) => ({
                code: c.code,
                name: `${c.flag} ${c.name}`,
              }))}
            />
          ) : value.liveKind === "category" ? (
            <FilteredSelect
              id="livetv-category"
              label="Categoría"
              value={value.livePick}
              onChange={(v) => patch({ livePick: v })}
              filter={value.liveFilter}
              options={IPTV_ORG_CATEGORIES}
            />
          ) : value.liveKind === "language" ? (
            <FilteredSelect
              id="livetv-language"
              label="Idioma"
              value={value.livePick}
              onChange={(v) => patch({ livePick: v })}
              filter={value.liveFilter}
              options={IPTV_ORG_LANGUAGES}
            />
          ) : (
            <FilteredSelect
              id="livetv-region"
              label="Región"
              value={value.livePick}
              onChange={(v) => patch({ livePick: v })}
              filter={value.liveFilter}
              options={IPTV_ORG_REGIONS}
            />
          )}

          {value.liveKind === "country" && countrySources.length > 1 && (
            <div
              role="radiogroup"
              aria-label={t("liveTV.sourceLabel", { defaultValue: "Lista de canales" })}
              className="flex flex-col gap-2"
            >
              <span className="text-sm font-medium text-text-secondary">
                {t("liveTV.sourceLabel", { defaultValue: "Lista de canales" })}
              </span>
              {countrySources.map((src, i) => {
                const checked = value.listSource === src.id;
                return (
                  <button
                    key={src.id}
                    type="button"
                    role="radio"
                    aria-checked={checked}
                    onClick={() => patch(listPatch(src))}
                    className={[
                      "rounded-(--radius-md) px-3.5 py-2.5 text-left transition-colors",
                      checked
                        ? "bg-accent/15 ring-1 ring-accent/40"
                        : "bg-white/[0.03] hover:bg-white/[0.06]",
                    ].join(" ")}
                  >
                    <span className="flex items-center gap-2 text-sm font-semibold text-text-primary">
                      {src.name}
                      {i === 0 && (
                        <span className="rounded-full bg-accent/20 px-2 text-[10.5px] leading-4 font-semibold text-accent">
                          {t("liveTV.sourceRecommended", { defaultValue: "Recomendada" })}
                        </span>
                      )}
                    </span>
                    <span className="mt-0.5 block text-xs text-text-muted">
                      {src.description}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        <SourceFields
          type={value.liveSource}
          value={value}
          onChange={patch}
          onTypeChange={(liveSource) => patch({ liveSource })}
        />
      )}

      <EpgField
        type={value.liveSource === "public" ? "m3u" : value.liveSource}
        value={value.epgURL}
        onChange={(epgURL) => patch({ epgURL })}
      />

      {/* Las públicas ya se eligen por país o idioma, y no lo dicen canal a
          canal: filtrar otra vez las dejaba vacías. */}
      {value.liveSource !== "public" && (
        <LanguageMultiSelect
          value={value.languageFilter}
          onChange={(v) => patch({ languageFilter: v })}
        />
      )}
      <TLSInsecureToggle
        value={value.tlsInsecure}
        onChange={(v) => patch({ tlsInsecure: v })}
      />

      {showPreflight && own && value.liveSource !== "m3u_file" && (
        <PreflightButton source={own.ok ? own.source : null} tlsInsecure={value.tlsInsecure} />
      )}
    </>
  );
}
