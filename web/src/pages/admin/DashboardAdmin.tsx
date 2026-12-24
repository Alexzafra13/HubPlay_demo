// DashboardAdmin — admin landing page ("Resumen") at /admin/dashboard.
//
// The previous iteration was a bento of stat cards: traffic-light
// header, Now Playing block, four-card inventory grid, two "quick
// action" buttons. Functional but visually monotone — it read as
// "AI-generated dashboard template" because every section was the
// same card-on-card-grid pattern.
//
// This redesign trades the bento for editorial blocks with distinct
// shapes: a single-line health strip up top, Now Playing as
// information-dense rows (avatar + title + progress + method), a
// two-column "this week" panel (poster bars per day + most watched), and the catalogue summary
// rendered as one-line prose. The visual rhythm changes block by
// block so the eye doesn't fall asleep on a uniform card grid.

import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import {
  Film,
  HardDrive,
  Library,
  PlayCircle,
  Radio,
  Tv,
  TrendingUp,
} from "lucide-react";
import {
  useAdminStorageDisks,
  useAdminStreamActivity,
  useAdminStreamSessions,
  useSystemStats,
} from "@/api/hooks";
import type {
  AdminDisk,
  SystemStats,
} from "@/api/types";
import { Spinner, EmptyState } from "@/components/common";
import { SectionHeader } from "@/components/admin/SectionHeader";
import { WeekPanels } from "@/components/admin/dashboard/WeekPanels";
import { NowPlayingPanel } from "./dashboard/NowPlayingPanel";
import { AdminPageHeader } from "./AdminPageHeader";
import { formatBytes } from "@/utils/formatBytes";
import { formatUptime } from "@/utils/formatUptime";
import type { TFunction } from "i18next";
import { GlassPanel } from "@/components/common/GlassPanel";

export default function DashboardAdmin() {
  const { t } = useTranslation();
  const {
    data: stats,
    isLoading,
    error,
  } = useSystemStats({ refetchInterval: 30_000 });
  const { data: activity } = useAdminStreamActivity(7);
  // Inspeccionamos las sesiones aqui solo para decidir si el bloque
  // "Now Playing" merece existir. La query se dedupea con la que
  // hace NowPlayingPanel internamente (TanStack Query las junta por
  // queryKey), asi que no hay double-fetch. Si no hay nadie viendo
  // nada, devolvemos null para esa seccion entera y la pagina pasa
  // de health-strip directo a "Esta semana" sin un panel vacio en
  // medio.
  const { data: liveSessions } = useAdminStreamSessions();
  const hasLiveSessions = (liveSessions?.length ?? 0) > 0;
  // Storage breakdown: peso por biblioteca + uso del disco fisico.
  // Cadencia 60s (los discos no cambian en tiempo real, solo con
  // scans). Si el endpoint falla por cualquier motivo, los bloques
  // que lo usan caen a "—" en vez de romper la pagina.
  const { data: storage } = useAdminStorageDisks();
  if (isLoading) {
    return (
      <div className="flex justify-center py-16">
        <Spinner size="lg" />
      </div>
    );
  }

  if (error || !stats) {
    return (
      <EmptyState
        title={t("admin.dashboard.unreachable")}
        description={error?.message ?? t("admin.system.unableToReach")}
      />
    );
  }

  const dbOk = stats.database.ok;
  const ffmpegOk = stats.ffmpeg.found;
  const allHealthy = dbOk && ffmpegOk;

  return (
    <div className="flex flex-col gap-8">
      <AdminPageHeader section="home" flush />
      {/* Health strip — one line of trust. No card chrome, no
          padding around its own bg — just a row of facts ending in
          a "ver detalles" link. The dot uses the success / error
          token so the eye registers state at peripheral vision. */}
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <span
          aria-hidden
          className="size-2 rounded-full"
          style={{
            background: allHealthy ? "var(--color-success)" : "var(--color-error)",
          }}
        />
        <span className="font-semibold text-text-primary">
          {allHealthy
            ? t("admin.summary.healthLineHealthy")
            : t("admin.summary.healthLineDegraded")}
        </span>
        <span className="text-text-muted">·</span>
        <span className="text-text-secondary">HubPlay {stats.server.version}</span>
        <span className="text-text-muted">·</span>
        <span className="text-text-secondary">
          {t("admin.summary.uptime", { uptime: formatUptime(stats.server.uptime_seconds) })}
        </span>
        <span className="ml-auto">
          <Link
            to="/admin/system"
            className="text-sm font-medium text-accent hover:underline"
          >
            {t("admin.summary.viewSystem")}
          </Link>
        </span>
      </header>



      {/* Now Playing — solo aparece cuando hay alguien reproduciendo.
          Si el server esta idle (caso comun en uso casero), nos
          ahorramos un panel vacio con header + descripcion + empty
          state, y la pagina pasa directa de "salud" a "esta semana".
          Cuando alguien arranca un stream, la seccion entera se
          monta (el panel internamente sigue siendo el de siempre,
          con SSE + kill mutation propios). */}
      {hasLiveSessions && (
        <section className="flex flex-col gap-4">
          <SectionHeader
            icon={PlayCircle}
            title={t("admin.summary.nowPlaying")}
            subtitle={t("admin.summary.nowPlayingSubtitle", {
              defaultValue: "Reproducciones en curso ahora mismo.",
            })}
          />
          <NowPlayingPanel />
        </section>
      )}

      <section className="flex flex-col gap-4">
        <SectionHeader
          icon={TrendingUp}
          title={t("admin.summary.thisWeek")}
          subtitle={t("admin.summary.thisWeekSubtitle", {
            defaultValue:
              "Tiempo total visualizado y los títulos que más arrastran.",
          })}
        />
        <WeekPanels week={activity?.buckets ?? []} />
      </section>

      {/* Catalogue — mini cards por content_type + linea inferior
          con el uso del disco fisico (gopsutil/disk.Usage). Es el
          "ultimo bloque editorial" - cuanto contenido tienes,
          repartido por tipo, y cuanto disco te queda. */}
      <section className="flex flex-col gap-4">
        <SectionHeader
          icon={Library}
          title={t("admin.summary.catalogue")}
          subtitle={t("admin.summary.catalogueSubtitle", {
            defaultValue: "Tamaño del catálogo y de la base de datos.",
          })}
        />
        <CatalogueBlock stats={stats} disks={storage?.disks ?? []} />
      </section>
    </div>
  );
}

// CatalogueBlock — el bloque inferior del dashboard. Reemplaza la
// prosa plana anterior por:
//
//   1. 3 mini cards (Películas / Series / Canales) con icon + count
//      Click va a /admin/libraries.
//   2. Una linea fina con DB size + total bibliotecas + (si hay datos
//      de storage) "X TB usados / Y TB en N discos".
//
// Si el catalogo esta vacio (total === 0) cae a un empty state con
// CTA "Crear biblioteca", mismo patron que la version anterior.
function CatalogueBlock({
  stats,
  disks,
}: {
  stats: SystemStats;
  disks: AdminDisk[];
}) {
  const { t } = useTranslation();
  const l = stats.libraries;

  if (l.total === 0) {
    return (
      <div className="flex flex-col gap-3 rounded-(--radius-lg) border border-dashed border-border bg-bg-card/50 p-5">
        <p className="text-sm text-text-secondary">
          {t("admin.dashboard.inventoryEmptyHint")}
        </p>
        <Link
          to="/admin/libraries"
          className="self-start rounded-(--radius-md) bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent-hover"
        >
          {t("admin.dashboard.actionGoToLibraries")}
        </Link>
      </div>
    );
  }

  // Solo las buckets con items > 0 para no pintar "0 series" cuando
  // el operador todavia no ha creado esa biblioteca.
  const buckets = l.by_type.filter((b) => b.items > 0);

  // Agregado de discos: sumamos used + total de TODOS los mounts
  // unicos. Si una biblioteca vive en /mnt/media y otra en /mnt/livetv,
  // mostramos suma. Mas honesto que reportar solo un disco.
  const diskTotal = disks.reduce((s, d) => s + d.total_bytes, 0);
  const diskUsed = disks.reduce((s, d) => s + d.used_bytes, 0);
  const diskPct = diskTotal > 0 ? (diskUsed / diskTotal) * 100 : 0;

  return (
    <div className="flex flex-col gap-3">
      <div className="grid gap-3 sm:grid-cols-3">
        {buckets.map((b) => (
          <ContentTypeCard
            key={b.content_type}
            contentType={b.content_type}
            items={b.items}
            t={t}
          />
        ))}
      </div>

      {/* Footer: DB + total bibliotecas + (opcional) disk usage.
          Una sola linea, muted, separada por punto medio. */}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-text-muted">
        <span>
          {t("admin.summary.librariesCount", {
            defaultValue: "{{count}} bibliotecas",
            count: l.total,
          })}
        </span>
        <span>·</span>
        <span>
          {t("admin.summary.databaseSize", {
            size: formatBytes(stats.database.size_bytes, "—"),
          })}
        </span>
        {disks.length > 0 && diskTotal > 0 && (
          <>
            <span>·</span>
            <span className="inline-flex items-center gap-1.5">
              <HardDrive className="size-3" />
              {t("admin.summary.diskUsage", {
                defaultValue: "{{used}} de {{total}} ({{pct}}%)",
                used: formatBytes(diskUsed, "—"),
                total: formatBytes(diskTotal, "—"),
                pct: diskPct.toFixed(0),
              })}
              <span aria-hidden className="h-1 w-24 overflow-hidden rounded-full bg-white/10">
                <span
                  className={`block h-full rounded-full ${
                    diskPct >= 90 ? "bg-error" : diskPct >= 75 ? "bg-warning" : "bg-accent"
                  }`}
                  style={{ width: `${diskPct}%` }}
                />
              </span>
            </span>
          </>
        )}
        <span className="ml-auto">
          <Link
            to="/admin/libraries"
            className="text-accent hover:underline"
          >
            {t("admin.summary.manageLibraries")} ›
          </Link>
        </span>
      </div>
    </div>
  );
}

// ContentTypeCard — uno de los 3 mini cards del catalogo. Icono
// tinted por tipo + count grande.
function ContentTypeCard({
  contentType,
  items,
  t,
}: {
  contentType: string;
  items: number;
  t: TFunction;
}) {
  const meta = contentTypeMeta(contentType, t);
  const Icon = meta.icon;
  return (
    <GlassPanel>
      <Link
        to="/admin/libraries"
        className="group flex flex-col gap-2.5 p-4"
      >
      <div className="flex items-center gap-2">
        <div className="rounded-md bg-accent/15 p-1.5 text-accent">
          <Icon className="size-3.5" />
        </div>
        <span className="text-xs font-medium uppercase tracking-wider text-text-muted">
          {meta.label}
        </span>
      </div>
      <span className="text-2xl font-semibold text-text-primary tabular-nums">
        {items.toLocaleString()}
      </span>
      </Link>
    </GlassPanel>
  );
}

function contentTypeMeta(
  contentType: string,
  t: TFunction,
): { icon: typeof Film; label: string } {
  switch (contentType) {
    case "movies":
      return {
        icon: Film,
        label: t("admin.summary.typeMoviesLabel", {
          defaultValue: "Películas",
        }),
      };
    case "shows":
      return {
        icon: Tv,
        label: t("admin.summary.typeShowsLabel", {
          defaultValue: "Series",
        }),
      };
    case "livetv":
      return {
        icon: Radio,
        label: t("admin.summary.typeLiveTVLabel", {
          defaultValue: "Live TV",
        }),
      };
    default:
      return { icon: Library, label: contentType };
  }
}
