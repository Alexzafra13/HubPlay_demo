import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Lock, Plus, Trash2 } from "lucide-react";
import { AdminCard } from "./AdminCard";
import {
  useAddons,
  useAddAddon,
  useAddonTorrents,
  useDeleteAddon,
  useSetAddonTorrents,
  useSetAddonTorrentUpload,
  useSetSourceLanguages,
  useSourceLanguages,
} from "@/api/hooks";
import { languageLabel } from "@/components/player/audioTracks";
import { GlassSwitch } from "@/components/common/GlassToggle";
import { GlassSelect } from "@/components/common/GlassSelect";
import type { AddonSource } from "@/api/types";
import { Button, EmptyState, Input, MutationError, Spinner } from "@/components/common";

// AddonsPanel — "Añadir fuente de streaming": se pega la URL del
// manifest.json y el servidor la valida pidiéndolo antes de guardar.

// Solo el host: la ruta de un add-on configurable lleva su
// configuración (a veces claves) y no debe verse en pantalla.
function hostOf(url: string) {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

// Qué da la fuente: con Torrentio sin debrid el reproductor no encontraba
// nada y no se sabía por qué.
function KindNote({ src }: { src: AddonSource }) {
  const { t } = useTranslation();
  if (src.kind === "debrid") {
    return (
      <p className="text-xs text-success">
        {t("admin.addons.kindDebrid", { defaultValue: "Debrid: solo se ofrece lo que el debrid ya tiene" })}
      </p>
    );
  }
  return src.torrent_engine ? (
    <p className="text-xs text-text-muted">{t("admin.addons.torrentsEngine")}</p>
  ) : (
    <p className="text-xs text-warning">{t("admin.addons.torrentsOff")}</p>
  );
}

// Interruptor del motor torrent: Torrentio sin debrid se ve desde el
// servidor, sin tocar el yaml ni reiniciar.
function TorrentsSwitch() {
  const { t } = useTranslation();
  const { data } = useAddonTorrents();
  const set = useSetAddonTorrents();
  if (!data) return null;
  const title = t("admin.addons.torrentsTitle");
  function change(on: boolean) {
    // Encenderlo expone la IP del servidor: que se sepa antes.
    if (on && !confirm(t("admin.addons.torrentsConfirm"))) return;
    set.mutate(on);
  }
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="flex min-w-0 flex-col gap-1">
        <span className="text-sm font-medium text-text-primary">{title}</span>
        <span className="text-xs text-text-muted">{t("admin.addons.torrentsHint")}</span>
        {data.locked && <span className="text-xs text-text-muted">{t("admin.addons.torrentsLocked")}</span>}
        {set.error && (
          <span role="alert" className="text-xs text-error">
            {set.error.message}
          </span>
        )}
      </div>
      <GlassSwitch checked={data.enabled} onChange={change} disabled={data.locked || set.isPending} aria-label={title} />
    </div>
  );
}

// Con el motor encendido: si llegan pares de fuera (el puerto está abierto)
// y cuánto se sube mientras se baja. Las dos cosas mandan en la velocidad.
function TorrentsNetwork() {
  const { t, i18n } = useTranslation();
  const { data } = useAddonTorrents();
  const setUpload = useSetAddonTorrentUpload();
  if (!data?.enabled || !data.net) return null;
  const { net } = data;
  const when = (iso: string) => new Date(iso).toLocaleString(i18n.language, { dateStyle: "short", timeStyle: "short" });
  const port = net.incoming_at
    ? { tone: "text-success", text: t("admin.addons.portOpen", { port: net.port, when: when(net.incoming_at) }) }
    : net.peered_at
      ? { tone: "text-warning", text: t("admin.addons.portClosed", { port: net.port }) }
      : { tone: "text-text-muted", text: t("admin.addons.portUnknown", { port: net.port }) };
  return (
    <div className="flex flex-col gap-3 rounded-(--radius-md) bg-white/[0.03] p-3">
      <div className="flex flex-col gap-1">
        <span className="text-sm font-medium text-text-primary">{t("admin.addons.portTitle")}</span>
        <span className={`text-xs ${port.tone}`}>{port.text}</span>
        {!net.incoming_at && <span className="text-xs text-text-muted">{t("admin.addons.portHow", { port: net.port })}</span>}
      </div>
      <div className="flex items-center justify-between gap-4">
        <div className="flex min-w-0 flex-col gap-1">
          <span className="text-sm font-medium text-text-primary">{t("admin.addons.uploadTitle")}</span>
          <span className="text-xs text-text-muted">{t("admin.addons.uploadHint")}</span>
        </div>
        <GlassSelect
          value={data.upload ?? "low"}
          onChange={(v) => setUpload.mutate(v as NonNullable<typeof data.upload>)}
          label={t("admin.addons.uploadTitle")}
          options={[
            { value: "low", label: t("admin.addons.uploadLow") },
            { value: "medium", label: t("admin.addons.uploadMedium") },
            { value: "unlimited", label: t("admin.addons.uploadUnlimited") },
          ]}
        />
      </div>
      <MutationError of={[setUpload]} />
    </div>
  );
}

// Idiomas de las fuentes: "solo castellano" (o los que sean). Ninguno
// marcado: todos. Se comprueba también en las pistas del fichero.
function LanguagesPicker() {
  const { t, i18n } = useTranslation();
  const { data } = useSourceLanguages();
  const set = useSetSourceLanguages();
  if (!data) return null;
  const locale: "es" | "en" = i18n.language?.startsWith("en") ? "en" : "es";
  const chosen = data.languages;
  function toggle(code: string) {
    set.mutate(chosen.includes(code) ? chosen.filter((c) => c !== code) : [...chosen, code]);
  }
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-1">
        <span className="text-sm font-medium text-text-primary">{t("admin.addons.langsTitle")}</span>
        <span className="text-xs text-text-muted">
          {chosen.length === 0 ? t("admin.addons.langsAll") : t("admin.addons.langsHint")}
        </span>
      </div>
      <div role="group" aria-label={t("admin.addons.langsTitle")} className="flex flex-wrap gap-2">
        {data.available.map((code) => {
          const on = chosen.includes(code);
          return (
            <button
              key={code}
              type="button"
              aria-pressed={on}
              disabled={set.isPending}
              onClick={() => toggle(code)}
              className={`rounded-full px-3 py-1 text-xs font-medium transition-colors ${
                on ? "bg-accent text-black" : "bg-white/[0.08] text-text-secondary hover:bg-white/[0.14]"
              }`}
            >
              {code === "spa" ? t("admin.addons.langSpa") : languageLabel(code, locale)}
            </button>
          );
        })}
      </div>
      {set.error && (
        <span role="alert" className="text-xs text-error">
          {set.error.message}
        </span>
      )}
    </div>
  );
}

// Cómo le va: si falla, desde cuándo y por qué (un bloqueo de la operadora
// se ve aquí y no como "no hay fuentes"); si no, cuándo respondió.
function HealthNote({ src }: { src: AddonSource }) {
  const { t, i18n } = useTranslation();
  const h = src.health;
  const when = (iso?: string) =>
    iso ? new Date(iso).toLocaleString(i18n.language, { dateStyle: "short", timeStyle: "short" }) : "";
  if (h?.failing || src.error) {
    return (
      <div className="text-xs">
        <p className="text-error [overflow-wrap:anywhere]" title={h?.last_error ?? src.error}>
          {h?.reason && h.last_error_at
            ? t("admin.addons.downSince", { when: when(h.last_error_at), reason: t(`online.failReason.${h.reason}`) })
            : t("admin.addons.down", { defaultValue: "No responde" })}
        </p>
        {h?.last_ok && <p className="text-text-muted">{t("admin.addons.lastOk", { when: when(h.last_ok) })}</p>}
      </div>
    );
  }
  if (!h?.last_ok) return null;
  return <p className="text-xs text-text-muted">{t("admin.addons.okAt", { when: when(h.last_ok) })}</p>;
}

export function AddonsPanel() {
  const { t } = useTranslation();
  const { data, isLoading, error } = useAddons();
  const add = useAddAddon();
  const del = useDeleteAddon();
  const [url, setUrl] = useState("");
  const [addError, setAddError] = useState<string | null>(null);

  const resourceLabel: Record<string, string> = {
    catalog: t("admin.addons.resCatalog", { defaultValue: "Catálogos" }),
    meta: t("admin.addons.resMeta", { defaultValue: "Fichas" }),
    stream: t("admin.addons.resStream", { defaultValue: "Streaming" }),
    subtitles: t("admin.addons.resSubtitles", { defaultValue: "Subtítulos" }),
  };

  // Solo lo que entiende un usuario; "addon_catalog" y otros internos no.
  const labels = (res: string[]) =>
    res.flatMap((r) => (resourceLabel[r] ? [resourceLabel[r]] : [])).join(", ");

  async function handleAdd(e: React.FormEvent) {
    e.preventDefault();
    setAddError(null);
    try {
      await add.mutateAsync(url.trim());
      setUrl("");
    } catch (err) {
      setAddError(
        err instanceof Error && err.message
          ? err.message
          : t("admin.addons.addError", { defaultValue: "No se pudo añadir." }),
      );
    }
  }

  function handleDelete(src: AddonSource) {
    const name = src.name || hostOf(src.manifest_url);
    if (!confirm(t("admin.addons.deleteConfirm", { name, defaultValue: `¿Quitar ${name}?` }))) return;
    del.mutate(src.manifest_url);
  }

  return (
    <AdminCard
      title={t("admin.addons.title", { defaultValue: "Fuentes de streaming" })}
      description={t("admin.addons.hint", {
        defaultValue: "Add-ons compatibles con Stremio. Se prueban en este orden al reproducir.",
      })}
    >
      {isLoading && <Spinner />}
      {error && (
        <EmptyState
          title={t("admin.addons.loadError", { defaultValue: "No se pudo cargar la lista" })}
          description={error.message}
        />
      )}
      {data && (
        <div className="flex flex-col gap-4">
          <TorrentsSwitch />
          <TorrentsNetwork />
          <LanguagesPicker />
          <ul className="divide-y divide-border rounded-(--radius-sm) border border-border">
            {data.map((src) => (
              <li key={src.manifest_url} className="flex items-center gap-3 px-3 py-2">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm text-text-primary">
                    {src.name || hostOf(src.manifest_url)}
                  </p>
                  <p className="text-xs text-text-muted [overflow-wrap:anywhere]">
                    {[hostOf(src.manifest_url), labels(src.resources)].filter(Boolean).join(" · ")}
                  </p>
                  <HealthNote src={src} />
                  {!src.error && src.kind && <KindNote src={src} />}
                </div>
                {src.local ? (
                  <span className="shrink-0 text-xs text-text-muted" title={t("admin.addons.localHint")}>
                    {t("admin.addons.local")}
                  </span>
                ) : src.builtin ? (
                  <span className="inline-flex shrink-0 items-center gap-1 text-xs text-text-muted">
                    <Lock size={12} aria-hidden />
                    {t("admin.addons.builtin", { defaultValue: "Configuración" })}
                  </span>
                ) : (
                  <button
                    type="button"
                    onClick={() => handleDelete(src)}
                    disabled={del.isPending}
                    aria-label={t("admin.addons.remove", {
                      name: src.name,
                      defaultValue: `Quitar ${src.name}`,
                    })}
                    className="shrink-0 rounded p-1 text-text-muted transition-colors hover:bg-bg-hover hover:text-error"
                  >
                    <Trash2 size={14} aria-hidden />
                  </button>
                )}
              </li>
            ))}
          </ul>
          <MutationError of={[del]} />

          <form onSubmit={handleAdd} className="flex min-w-0 flex-col gap-2 sm:flex-row">
            <div className="min-w-0 sm:flex-1">
              <Input
              type="url"
              inputMode="url"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://…/manifest.json"
              aria-label={t("admin.addons.urlLabel", { defaultValue: "Añadir fuente de streaming" })}
              aria-describedby={addError ? "addon-add-error" : undefined}
              aria-invalid={addError ? true : undefined}
              className="w-full font-mono text-sm"
              required
            />
            </div>
            <Button type="submit" isLoading={add.isPending} disabled={!url.trim()}>
              <Plus size={14} aria-hidden />
              {t("admin.addons.addCta", { defaultValue: "Añadir" })}
            </Button>
          </form>
          {addError && (
            <p id="addon-add-error" role="alert" className="-mt-2 text-sm text-error">
              {addError}
            </p>
          )}
        </div>
      )}
    </AdminCard>
  );
}
