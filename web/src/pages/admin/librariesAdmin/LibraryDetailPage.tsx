// LibraryDetailPage — per-library management surface.
//
// Why this page exists:
//   The livetv admin panel (4 tabs: sources / sin guía / unhealthy /
//   schedule) used to render INSIDE every LibraryCard on the libraries
//   list. With two livetv libraries the page became two stacked
//   sub-apps with their own tab bars, scroll regions and badge
//   counts. On mobile it was unusable. On desktop it broke the
//   "list = scannable rows" mental model that every Plex/Jellyfin
//   admin relies on.
//
// The fix is structural: each livetv library gets its OWN page,
// reachable via the "Gestionar" button on its row. The list goes
// back to being a list. The detail page is where the panel breathes
// — full-width tabs, no competition from siblings.
//
// Non-livetv libraries don't need this page (their card has every
// action they need). If the user navigates here directly with a
// non-livetv id we show a minimal info view instead of a 404, so
// a deep link from notes / bookmarks doesn't dead-end.

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate, useParams } from "react-router";
import { ChevronLeft, RefreshCw, CalendarClock } from "lucide-react";
import {
  useLibrary,
  useLibraryEPGSources,
  useRefreshEPG,
  useRefreshM3U,
} from "@/api/hooks";
import { Spinner, EmptyState, Button } from "@/components/common";
import { LivetvAdminPanel } from "@/components/admin/LivetvAdminPanel";
import { hasBuiltInGuide } from "@/components/admin/livetv/health";
import type { Library } from "@/api/types";

export default function LibraryDetailPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { id } = useParams<{ id: string }>();
  const { data: library, isLoading, error } = useLibrary(id ?? "");

  function back() {
    navigate("/admin/libraries");
  }

  if (isLoading) {
    return (
      <div className="flex items-center justify-center py-20">
        <Spinner size="md" />
      </div>
    );
  }

  if (error || !library) {
    return (
      <EmptyState
        title={t("admin.libraries.failedToLoad")}
        description={t("common.loadErrorHint")}
        action={
          <Button variant="secondary" onClick={back}>
            {t("common.back", { defaultValue: "Volver" })}
          </Button>
        }
      />
    );
  }

  const isLivetv = library.content_type === "livetv";
  const typeLabel = {
    movies: t("contentTypes.movies"),
    shows: t("contentTypes.tvShows"),
    livetv: t("contentTypes.liveTV"),
  }[library.content_type as string] ?? library.content_type;
  const count = library.item_count ?? 0;

  return (
    <div className="flex min-w-0 flex-col gap-5">
      {/* Page header: back link, name, plain-language meta and the
          two everyday actions. Actions go full-width under the title
          on phones and sit to the right on wider screens. */}
      <header className="flex min-w-0 flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <button
            type="button"
            onClick={back}
            className="-ml-1 inline-flex items-center gap-1 rounded-(--radius-sm) px-1 py-0.5 text-[13px] text-text-muted transition-colors hover:text-text-primary"
          >
            <ChevronLeft className="size-4" aria-hidden="true" />
            {t("admin.libraries.title")}
          </button>
          <h2 className="mt-1 truncate text-xl font-semibold tracking-tight text-text-primary sm:text-2xl">
            {library.name}
          </h2>
          <p className="mt-1 text-[13px] text-text-muted tabular-nums">
            {typeLabel}
            {" · "}
            {isLivetv
              ? t("admin.libraries.channelCount", {
                  defaultValue: "{{count}} canales",
                  count,
                })
              : t("admin.libraries.itemCountN", {
                  defaultValue: "{{count}} elementos",
                  count,
                })}
          </p>
        </div>
        {isLivetv && <LivetvHeaderActions library={library} />}
      </header>

      {isLivetv ? (
        <LivetvAdminPanel library={library} />
      ) : (
        <EmptyState
          title={t("admin.libraries.detailNotAvailable", {
            defaultValue: "No hay configuración avanzada para este tipo",
          })}
          description={t("admin.libraries.detailNotAvailableHint", {
            defaultValue:
              "Las acciones diarias (escanear, actualizar metadatos / imágenes, editar) están en la lista. Esta vista de detalle existe sobre todo para bibliotecas en directo.",
          })}
          action={
            <Button variant="secondary" onClick={back}>
              {t("common.back", { defaultValue: "Volver" })}
            </Button>
          }
        />
      )}
    </div>
  );
}

/** "Actualizar canales" / "Actualizar guía" with inline feedback. */
function LivetvHeaderActions({ library }: { library: Library }) {
  const { t } = useTranslation();
  const refreshM3U = useRefreshM3U();
  const refreshEPG = useRefreshEPG();
  const { data: sources = [] } = useLibraryEPGSources(library.id);
  const hasGuide = sources.length > 0 || hasBuiltInGuide(library);
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);

  return (
    <div className="flex flex-col gap-2 sm:items-end">
      <div className="grid grid-cols-2 gap-2 sm:flex">
        <Button
          variant="secondary"
          size="sm"
          isLoading={refreshM3U.isPending}
          onClick={() => {
            setMessage(null);
            refreshM3U.mutate(library.id, {
              onSuccess: (data) =>
                setMessage({
                  ok: true,
                  text: t("admin.libraries.refreshM3USuccess", {
                    defaultValue: "{{count}} canales importados",
                    count: data.channels_imported,
                  }),
                }),
              onError: () =>
                setMessage({
                  ok: false,
                  text: t("admin.libraries.refreshM3UFailed", {
                    defaultValue: "No se pudo refrescar el M3U.",
                  }),
                }),
            });
          }}
        >
          <RefreshCw className="size-3.5" aria-hidden="true" />
          {t("admin.libraries.refreshM3U", { defaultValue: "Actualizar canales" })}
        </Button>
        <Button
          variant="secondary"
          size="sm"
          isLoading={refreshEPG.isPending}
          disabled={!hasGuide}
          title={
            hasGuide
              ? undefined
              : t("admin.libraries.noEPGSourceHint", {
                  defaultValue: "Añade una fuente en la pestaña Guía EPG.",
                })
          }
          onClick={() => {
            setMessage(null);
            refreshEPG.mutate(library.id, {
              onSuccess: (data) =>
                setMessage({
                  ok: true,
                  text: t("admin.libraries.refreshEPGSuccess", {
                    defaultValue: "{{count}} programas importados",
                    count: data.programs_imported,
                  }),
                }),
              onError: () =>
                setMessage({
                  ok: false,
                  text: t("admin.libraries.refreshEPGFailed", {
                    defaultValue: "No se pudo refrescar la guía EPG.",
                  }),
                }),
            });
          }}
        >
          <CalendarClock className="size-3.5" aria-hidden="true" />
          {t("admin.libraries.refreshGuide", { defaultValue: "Actualizar guía" })}
        </Button>
      </div>
      {message && (
        <p
          role="status"
          className={`text-xs ${message.ok ? "text-success" : "text-error"}`}
        >
          {message.text}
        </p>
      )}
    </div>
  );
}
