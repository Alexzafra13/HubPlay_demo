import type { TFunction } from "i18next";
import type { Library, LibraryEPGSource } from "@/api/types";

export type HealthStatus = "ok" | "warning" | "critical" | "pending";

export interface HealthReport {
  status: HealthStatus;
  label: string;
  detail: string;
}

/** Guía sin fuentes añadidas: la URL de la propia biblioteca o la del
 *  servidor Xtream. Lo mismo que lee el servidor (guideSources). */
export function hasBuiltInGuide(library: Library): boolean {
  return !!library.epg_url || library.source_type === "xtream";
}

// Translates raw counts into a single status + human label so the
// header conveys "is this library in trouble?" at a glance.

// Coverage threshold below which the library is considered to have an
// "EPG gap" worth surfacing as a warning. 70% is generous: most catalog
// sources cover ~80%+ of a country playlist, so dropping under this
// usually means the source died, the wrong source is selected, or the
// playlist drifted (channel renamed upstream).
const epgCoverageWarnPct = 70;

export function computeHealth(
  t: TFunction,
  {
    totalChannels,
    sources,
    builtInGuide,
    unhealthyCount,
    withoutEPGCount,
  }: {
    totalChannels: number;
    sources: LibraryEPGSource[];
    /** La biblioteca trae guía sin fuentes añadidas (ver hasBuiltInGuide). */
    builtInGuide: boolean;
    unhealthyCount: number;
    withoutEPGCount: number;
  },
): HealthReport {
  if (totalChannels === 0) {
    return {
      status: "pending",
      label: t("admin.livetv.health.pending", {
        defaultValue: "Pendiente de importar",
      }),
      detail: t("admin.livetv.health.pendingHint", {
        defaultValue: 'Pulsa "Actualizar canales" para traer el M3U.',
      }),
    };
  }

  if (sources.length === 0 && !builtInGuide) {
    return {
      status: "warning",
      label: t("admin.livetv.health.noSources", {
        defaultValue: "Sin fuente EPG",
      }),
      detail: t("admin.livetv.health.noSourcesHint", {
        defaultValue:
          "Los canales funcionan; la guía no aparecerá hasta añadir una fuente.",
      }),
    };
  }

  const failing = sources.filter((s) => s.last_status === "error").length;
  const neverRefreshed = sources.filter(
    (s) => s.last_status === "" || s.last_status === null,
  ).length;

  if (failing > 0 && failing === sources.length) {
    return {
      status: "critical",
      label: t("admin.livetv.health.allFailing", {
        defaultValue: "Todas las fuentes EPG fallan",
      }),
      detail: t("admin.livetv.health.allFailingHint", {
        defaultValue: "Revisa las URLs o añade una fuente alternativa.",
      }),
    };
  }

  const warnings: string[] = [];
  if (failing > 0) {
    warnings.push(
      t("admin.livetv.health.someFailing", {
        defaultValue: "{{count}} fuente(s) fallando",
        count: failing,
      }),
    );
  }
  if (unhealthyCount > 0) {
    warnings.push(
      t("admin.livetv.health.unhealthy", {
        defaultValue: "{{count}} canal(es) con fallos de conexión",
        count: unhealthyCount,
      }),
    );
  }
  // Low EPG coverage is a real problem: a "Live TV" tab that can't tell
  // you what's on now is half-broken. We only flag once the user has a
  // baseline (at least one source reported back), so a freshly-added
  // source doesn't immediately scream "warning".
  const epgPct =
    totalChannels > 0
      ? ((totalChannels - withoutEPGCount) / totalChannels) * 100
      : 100;
  const sourcesEverRefreshed =
    sources.some((s) => s.last_status === "ok") ||
    // La guía propia no guarda estado: ya se ha leído si algún canal la tiene.
    (builtInGuide && withoutEPGCount < totalChannels);
  if (sourcesEverRefreshed && epgPct < epgCoverageWarnPct) {
    warnings.push(
      t("admin.livetv.health.lowEpgCoverage", {
        defaultValue: "cobertura EPG baja ({{pct}}%)",
        pct: Math.round(epgPct),
      }),
    );
  }
  if (warnings.length > 0) {
    return {
      status: "warning",
      label: t("admin.livetv.health.attention", {
        defaultValue: "Atención",
      }),
      detail: warnings.join(" · "),
    };
  }

  if (sources.length > 0 && neverRefreshed === sources.length) {
    return {
      status: "pending",
      label: t("admin.livetv.health.neverRefreshed", {
        defaultValue: "EPG sin refrescar aún",
      }),
      detail: t("admin.livetv.health.neverRefreshedHint", {
        defaultValue: 'Pulsa "Actualizar EPG" para cargar la guía.',
      }),
    };
  }

  return {
    status: "ok",
    label: t("admin.livetv.health.ok", { defaultValue: "Todo en orden" }),
    detail: "",
  };
}
