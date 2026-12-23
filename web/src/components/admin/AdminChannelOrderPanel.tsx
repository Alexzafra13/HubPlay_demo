// AdminChannelOrderPanel — admin curation surface for a library's
// channel list. The admin reorders the default view every
// non-admin user inherits, and toggles per-channel visibility as
// a hard constraint (downstream the per-user overlay can only
// hide more, not surface what the admin removed).
//
// Mirrors LiveTvCustomize for the per-user counterpart — same
// editor component, different mutation endpoints and a different
// scope hint at the top.

import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  useAdminChannelsForOrder,
  useLibraries,
  useRefreshLogosFromIPTVOrg,
  useReplaceLibraryChannelOrder,
  useResetLibraryChannelOrder,
} from "@/api/hooks";
import { Button, MutationError, Spinner } from "@/components/common";
import { Sparkles } from "lucide-react";
import { arrayMove } from "@dnd-kit/sortable";
import {
  ChannelOrderEditor,
  type DraftChannel,
} from "@/components/livetv/ChannelOrderEditor";
import { ALL_LISTS } from "@/api/types";
import { GlassSelect } from "@/components/common/GlassSelect";
import { draftChannel } from "@/components/livetv/draftChannel";
import { ChannelLogoEditor } from "./ChannelLogoEditor";
import { ChannelPresetBar } from "./ChannelPresetBar";

/** Con más de una lista de TV se puede ordenar esta o todas juntas. */
export function AdminChannelOrderPanel({ libraryId }: { libraryId: string }) {
  const { t } = useTranslation();
  const { data: libraries } = useLibraries();
  const lists = (libraries ?? []).filter((l) => l.content_type === "livetv");
  const [allLists, setAllLists] = useState(false);
  const scope = allLists ? ALL_LISTS : libraryId;

  return (
    <>
      {lists.length > 1 && (
        <GlassSelect
          value={scope}
          onChange={(v) => setAllLists(v === ALL_LISTS)}
          label={t("admin.livetv.channelOrder.scope")}
          className="mb-4 w-full sm:w-72"
          options={[
            { value: libraryId, label: t("admin.livetv.channelOrder.onlyThisList") },
            { value: ALL_LISTS, label: t("livetv.customize.allLists") },
          ]}
        />
      )}
      <ChannelOrderForm
        key={scope}
        libraryId={scope}
        listNames={allLists ? new Map(lists.map((l) => [l.id, l.name])) : undefined}
      />
    </>
  );
}

interface Props {
  /** Una biblioteca o ALL_LISTS. */
  libraryId: string;
  listNames?: Map<string, string>;
}

function ChannelOrderForm({ libraryId, listNames }: Props) {
  const { t } = useTranslation();
  const allLists = libraryId === ALL_LISTS;
  const channelsQ = useAdminChannelsForOrder(libraryId);
  const replaceOrder = useReplaceLibraryChannelOrder();
  const resetOrder = useResetLibraryChannelOrder();

  const [draft, setDraft] = useState<DraftChannel[]>([]);
  const [seededFor, setSeededFor] = useState<string | null>(null);
  const [seededData, setSeededData] = useState<unknown>(null);
  const [dirty, setDirty] = useState(false);
  const [savedMessage, setSavedMessage] = useState<string | null>(null);
  // Logo override modal state. `editingLogoFor` guarda el id del canal
  // que el operador acaba de clickar; el modal se renderiza con su
  // metadata (nombre, iniciales, colores). null = modal cerrado.
  const [editingLogoFor, setEditingLogoFor] = useState<string | null>(null);

  // Render-time seed (same trick LiveTvCustomize uses): al cambiar de
  // biblioteca o, sin cambios pendientes, al llegar datos nuevos (tras
  // "Actualizar canales" faltaban los canales nuevos). Con cambios sin
  // guardar no se pisa el borrador.
  const freshData = !dirty && channelsQ.data !== seededData;
  if (libraryId && channelsQ.data && (seededFor !== libraryId || freshData)) {
    setSeededFor(libraryId);
    setSeededData(channelsQ.data);
    setDraft(
      channelsQ.data.map((c) => draftChannel(c, listNames)),
    );
    setDirty(false);
    if (seededFor !== libraryId) setSavedMessage(null);
  }

  // Los logos no son parte del borrador: se cambian aparte (iptv-org, editor
  // de logo) y tienen que verse aunque haya un orden sin guardar.
  const shown = useMemo(() => {
    const byId = new Map(channelsQ.data?.map((c) => [c.id, c]));
    return draft.map((d) => {
      const c = byId.get(d.id);
      return {
        ...d,
        logo_url: c?.logo_url ?? undefined,
        logo_initials: c?.logo_initials,
        logo_bg: c?.logo_bg,
        logo_fg: c?.logo_fg,
      };
    });
  }, [draft, channelsQ.data]);

  /** El orden lo ha reescrito el servidor: se tira el borrador. */
  const reseed = useCallback(async () => {
    await channelsQ.refetch();
    setDirty(false);
    setSeededData(null);
  }, [channelsQ]);

  const reorder = useCallback((from: number, to: number) => {
    setDraft((d) => {
      if (from === to || from < 0 || to < 0 || from >= d.length || to >= d.length) {
        return d;
      }
      return arrayMove(d, from, to);
    });
    setDirty(true);
    setSavedMessage(null);
  }, []);

  const toggleHidden = useCallback((index: number) => {
    setDraft((d) => {
      const next = d.slice();
      next[index] = { ...next[index], hidden: !next[index].hidden };
      return next;
    });
    setDirty(true);
    setSavedMessage(null);
  }, []);

  const bulkSetHidden = useCallback((ids: string[], hidden: boolean) => {
    if (ids.length === 0) return;
    const idSet = new Set(ids);
    setDraft((d) =>
      d.map((c) => (idSet.has(c.id) ? { ...c, hidden } : c)),
    );
    setDirty(true);
    setSavedMessage(null);
  }, []);

  const handleSave = useCallback(() => {
    // Una sola pasada para los dos arrays — antes hacíamos map + filter
    // + map (3 recorridos sobre la misma lista, hasta cientos de canales).
    const orderedIDs: string[] = [];
    const hiddenIDs: string[] = [];
    for (const c of draft) {
      orderedIDs.push(c.id);
      if (c.hidden) hiddenIDs.push(c.id);
    }
    replaceOrder.mutate(
      { libraryId, ordered_channel_ids: orderedIDs, hidden_channel_ids: hiddenIDs },
      {
        onSuccess: () => {
          setDirty(false);
          setSavedMessage(t("admin.livetv.channelOrder.saved", { defaultValue: "Orden guardado." }));
        },
      },
    );
  }, [draft, libraryId, replaceOrder, t]);

  const handleReset = useCallback(() => {
    const msg = t(allLists ? "admin.livetv.channelOrder.resetAllConfirm" : "admin.livetv.channelOrder.resetConfirm");
    if (!confirm(msg)) return;
    resetOrder.mutate(libraryId, {
      onSuccess: () =>
        void reseed().then(() =>
          setSavedMessage(
            t("admin.livetv.channelOrder.resetDone", { defaultValue: "Orden restaurado al del M3U." }),
          ),
        ),
    });
  }, [allLists, libraryId, reseed, resetOrder, t]);

  const hint = useMemo(
    () =>
      t("admin.livetv.channelOrder.scopeHint", {
        defaultValue:
          "Este es el orden por defecto que ven todos los usuarios. Cada usuario puede personalizar el suyo encima, pero NO puede mostrar los canales que ocultes aquí.",
      }),
    [t],
  );

  const editingChannel = editingLogoFor
    ? shown.find((c) => c.id === editingLogoFor)
    : null;

  const refreshLogos = useRefreshLogosFromIPTVOrg();
  const [iptvOrgMessage, setIPTVOrgMessage] = useState<string | null>(null);

  const handleIPTVOrgRefresh = useCallback(async () => {
    setIPTVOrgMessage(null);
    try {
      const res = await refreshLogos.mutateAsync(libraryId);
      // Mensaje rico: explica el "por qué" cuando updated=0. Sin esto
      // el operador ve "0 canales actualizados" sin pista de si es
      // porque ya tenía logos, sin tvg-id, o no hay match en la base.
      if (res.updated > 0) {
        setIPTVOrgMessage(
          t("admin.livetv.channelOrder.iptvOrgDone", {
            defaultValue: "Se han añadido logos a {{count}} canales desde iptv-org.",
            count: res.updated,
          }),
        );
      } else {
        const parts: string[] = [];
        if (res.already_have_logo > 0) {
          parts.push(
            t("admin.livetv.channelOrder.iptvOrgAlreadyHave", {
              defaultValue: "{{count}} ya tenían logo del M3U",
              count: res.already_have_logo,
            }),
          );
        }
        if (res.without_tvg_id > 0) {
          parts.push(
            t("admin.livetv.channelOrder.iptvOrgNoTvgID", {
              defaultValue: "{{count}} sin tvg-id (necesario para buscar)",
              count: res.without_tvg_id,
            }),
          );
        }
        if (res.not_in_database > 0) {
          parts.push(
            t("admin.livetv.channelOrder.iptvOrgNotInDB", {
              defaultValue: "{{count}} sin coincidencia en iptv-org",
              count: res.not_in_database,
            }),
          );
        }
        if (res.skipped_has_override > 0) {
          parts.push(
            t("admin.livetv.channelOrder.iptvOrgHasOverride", {
              defaultValue: "{{count}} ya tenían override manual",
              count: res.skipped_has_override,
            }),
          );
        }
        const breakdown = parts.length > 0 ? ` (${parts.join(", ")})` : "";
        setIPTVOrgMessage(
          t("admin.livetv.channelOrder.iptvOrgNoneUpdated", {
            defaultValue: "Ningún canal actualizado{{breakdown}}.",
            breakdown,
          }),
        );
      }
    } catch {
      // Lo enseña refreshLogos.isError.
    }
  }, [libraryId, refreshLogos, t]);

  return (
    <>
      {/* Herramientas: acciones de un clic que reescriben logos u orden
          de toda la lista. Lado a lado en escritorio, apiladas en móvil. */}
      {!allLists && (
        <div className="mb-4 grid min-w-0 gap-3 lg:grid-cols-2">
          <ChannelPresetBar libraryId={libraryId} onApplied={reseed} />

          <section className="flex min-w-0 flex-col gap-3 rounded-(--radius-md) border border-border bg-bg-elevated/40 p-3">
            <div className="min-w-0">
              <h3 className="text-sm font-semibold text-text-primary">
                {t("admin.livetv.channelOrder.iptvOrgTitle", {
                  defaultValue: "Logos de canales",
                })}
              </h3>
              <p className="mt-0.5 text-xs text-text-muted">
                {t("admin.livetv.channelOrder.iptvOrgHint", {
                  defaultValue:
                    "Busca logos en la base pública de iptv-org para los canales que no tengan tvg-logo en el M3U.",
                })}
              </p>
            </div>
            <Button
              variant="secondary"
              size="sm"
              className="mt-auto self-start"
              onClick={handleIPTVOrgRefresh}
              disabled={refreshLogos.isPending}
            >
              {refreshLogos.isPending ? (
                <Spinner size="sm" />
              ) : (
                <Sparkles className="size-3.5" />
              )}
              {t("admin.livetv.channelOrder.iptvOrgButton", {
                defaultValue: "Buscar logos en iptv-org",
              })}
            </Button>
            {iptvOrgMessage && (
              <p role="status" className="text-xs text-success">
                {iptvOrgMessage}
              </p>
            )}
            {refreshLogos.isError && (
              <p role="alert" className="text-xs text-error">
                {t("admin.livetv.channelOrder.iptvOrgError", {
                  defaultValue: "No se ha podido contactar con iptv-org. Inténtalo de nuevo.",
                })}
              </p>
            )}
          </section>
        </div>
      )}

      <MutationError of={[replaceOrder, resetOrder]} className="mb-3" />
      <ChannelOrderEditor
        draft={shown}
        loading={channelsQ.isLoading}
        onReorder={reorder}
        onToggleHidden={toggleHidden}
        onBulkSetHidden={bulkSetHidden}
        onEditLogo={setEditingLogoFor}
        onSave={handleSave}
        onReset={handleReset}
        dirty={dirty}
        savePending={replaceOrder.isPending}
        resetPending={resetOrder.isPending}
        savedMessage={savedMessage}
        hint={hint}
        saveLabelKey="admin.livetv.channelOrder.save"
        resetLabelKey="admin.livetv.channelOrder.reset"
        emptyTitleKey="admin.livetv.channelOrder.empty"
        emptyHintKey="admin.livetv.channelOrder.emptyHint"
      />
      {editingChannel && (
        <ChannelLogoEditor
          isOpen={true}
          onClose={() => setEditingLogoFor(null)}
          channelID={editingChannel.id}
          channelName={editingChannel.name}
          proxyLogoURL={editingChannel.logo_url ?? `/api/v1/channels/${encodeURIComponent(editingChannel.id)}/logo`}
          initials={editingChannel.logo_initials ?? "?"}
          initialsBg={editingChannel.logo_bg ?? "#1f2937"}
          initialsFg={editingChannel.logo_fg ?? "#ffffff"}
        />
      )}
    </>
  );
}
