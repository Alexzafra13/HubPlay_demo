import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  useResetSystemSetting,
  useSystemSettings,
  useUpdateSystemSetting,
} from "@/api/hooks";
import type { SystemSetting } from "@/api/types";
import { Button, Input, Spinner } from "@/components/common";
import type { TFunction } from "i18next";
import { GlassPanel } from "@/components/common/GlassPanel";

// SystemSettingsSection renders the runtime-editable subset of the
// server config (server.base_url, hardware_acceleration.*) the admin
// can change without touching hubplay.yaml. Each row is its own form
// with a Save button so the operator can edit one thing at a time
// and see the result in the same place — same UX shape Plex /
// Jellyfin / Sonarr use.
//
// Layout: a single vertical stack instead of a 2-col card grid.
// Modelled after macOS System Settings and the Vercel project
// settings — each row is a horizontal card with the label/hint on
// the left and the control on the right. Reads at a glance, scales
// to N settings without orphaning a half-empty row, and lets one
// row's hint copy span more characters when it needs to.
//
// Why per-row save (instead of a single global Save at the bottom):
// settings have heterogeneous restart semantics (HWAccel needs a
// container restart, base_url applies live), so a single Save would
// have to either lie about that or render a per-row banner anyway.
/** Setting groups by backend key prefix. Pages pick which ones they
 *  show: Reproducción → streaming + playback, Red y acceso → connection. */
export type SettingGroupId = "connection" | "streaming" | "playback" | "other";

export function SystemSettingsSection({
  groups: only,
}: {
  groups?: SettingGroupId[];
} = {}) {
  const { t } = useTranslation();
  const { data, isLoading, error } = useSystemSettings();

  if (isLoading) {
    return (
      <div className="flex justify-center py-6">
        <Spinner size="md" />
      </div>
    );
  }

  if (error || !data) {
    return (
      <p className="text-sm text-text-muted">
        {error?.message ?? t("admin.system.settingsLoadFailed")}
      </p>
    );
  }

  const grouped = groupSettings(data.settings).filter(
    (g) => !only || only.includes(g.id as SettingGroupId),
  );
  const showHeadings = grouped.length > 1;

  return (
    <div className="flex flex-col gap-8">
      {grouped.map((group) => (
        <div key={group.id} className="flex flex-col gap-2">
          {showHeadings && (
            <h3 className="text-sm font-medium text-text-secondary">
              {t(`admin.system.settingsGroup.${group.id}`, {
                defaultValue: group.fallbackLabel,
              })}
            </h3>
          )}
          <GlassPanel>
            <ul className="divide-y divide-white/10">
            {group.settings.map((s) => (
              <li key={s.key}>
                <SettingRow setting={s} />
              </li>
            ))}
            </ul>
          </GlassPanel>
        </div>
      ))}
    </div>
  );
}

// groupSettings asigna cada setting a una categoria mental segun el
// prefijo del key del backend. Settings desconocidos van al grupo
// "general" - mejor mostrarlos que perderlos si añadimos un setting
// nuevo en backend y este grouper no se actualiza.
function groupSettings(settings: SystemSetting[]): SettingGroup[] {
  const buckets: Record<string, SystemSetting[]> = {
    connection: [],
    streaming: [],
    playback: [],
    other: [],
  };
  for (const s of settings) {
    const { key } = s;
    if (key.startsWith("server.")) buckets.connection.push(s);
    else if (
      key.startsWith("hardware_acceleration.") ||
      key.startsWith("streaming.")
    )
      buckets.streaming.push(s);
    else if (key.startsWith("playback.")) buckets.playback.push(s);
    else buckets.other.push(s);
  }
  const groups: SettingGroup[] = [];
  if (buckets.connection.length > 0)
    groups.push({
      id: "connection",
      fallbackLabel: "Conexión",
      settings: buckets.connection,
    });
  if (buckets.streaming.length > 0)
    groups.push({
      id: "streaming",
      fallbackLabel: "Streaming",
      settings: buckets.streaming,
    });
  if (buckets.playback.length > 0)
    groups.push({
      id: "playback",
      fallbackLabel: "Reproducción",
      settings: buckets.playback,
    });
  if (buckets.other.length > 0)
    groups.push({
      id: "other",
      fallbackLabel: "Otros",
      settings: buckets.other,
    });
  return groups;
}

interface SettingGroup {
  id: string;
  fallbackLabel: string;
  settings: SystemSetting[];
}

interface SettingRowProps {
  setting: SystemSetting;
}

// SettingRow is the per-key form. Renders an <input> for free-text
// settings and a <select> for enum-shaped ones. When the enum
// collapses to a single allowed value, the select would be a
// pointless one-item dropdown — we show it as plain readonly text
// instead so the row doesn't read as broken.
function SettingRow({ setting }: SettingRowProps) {
  const { t } = useTranslation();
  const update = useUpdateSystemSetting();
  const reset = useResetSystemSetting();

  // Local draft mirrors the effective value but tracks what the user
  // has typed. Resyncing on `setting.effective` (after save / reset
  // mutations rewrite the cache) keeps the input current without a
  // re-mount loop.
  const [draft, setDraft] = useState(setting.effective);
  // Sync local draft when the canonical value flips (admin saved
  // from another tab, or an upstream invalidation rewrote the
  // cache). The lint rule (set-state-in-effect) is too strict for
  // this controlled-mirror pattern; the alternative — keying the
  // whole row by setting.effective — would re-mount the input and
  // wipe the user's in-progress typing on every cache refetch.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => setDraft(setting.effective), [setting.effective]);

  const dirty = draft !== setting.effective;
  const isSaving = update.isPending;
  const isResetting = reset.isPending;
  const errorMsg =
    update.error && update.variables?.key === setting.key
      ? update.error.message
      : undefined;

  // Block save on empty drafts. Saving "" would write an empty
  // override, which is semantically distinct from "no override" and
  // almost never what the operator wants — they're trying to clear
  // the value, which is what the Reset button is for. Disabling Save
  // and pointing at Reset is friendlier than letting the write
  // succeed and producing a "configured but blank" effective value.
  const draftEmpty = draft.trim() === "";
  const canSave = dirty && !draftEmpty && !isSaving && !isResetting;

  // Single-allowed-value collapse. When the backend reports just one
  // option (e.g. `hardware_acceleration.preferred` with no GPU
  // detected → only "auto"), a 1-item dropdown reads as a UI bug.
  const isLockedEnum =
    !!setting.allowed_values && setting.allowed_values.length === 1;
  const isMultiEnum =
    !!setting.allowed_values && setting.allowed_values.length > 1;

  // `playback.force_direct_play = true` is the panel's single most
  // dangerous toggle: it bypasses the capability waterfall for every
  // client and means a TV / phone that can't decode an HEVC + EAC3
  // file will just refuse to play. Plenty of operators will flip it
  // thinking "I'll save CPU" and then get bug reports they can't
  // explain. Block the save behind a confirm so the intent is
  // explicit. Disabling it again doesn't need the prompt — going back
  // to the safe default is always OK.
  const requiresDangerousConfirm =
    setting.key === "playback.force_direct_play" && draft === "true";
  const onSave = () => {
    if (!canSave) return;
    if (requiresDangerousConfirm) {
      const ok = window.confirm(
        t("admin.system.forceDirectPlayConfirm", {
          defaultValue:
            "Vas a desactivar la transcodificación para TODOS los clientes. Cualquier reproductor que no pueda decodificar un archivo nativamente dejará de funcionar. ¿Seguro?",
        }),
      );
      if (!ok) return;
    }
    update.mutate({ key: setting.key, value: draft });
  };

  const onReset = () => {
    reset.mutate({ key: setting.key });
  };

  const labelText = t(
    `admin.system.settings.${settingI18nKey(setting.key)}.label`,
    settingFallbackLabel(setting.key),
  );
  const hintText = t(
    `admin.system.settings.${settingI18nKey(setting.key)}.hint`,
    setting.hint,
  );

  const showActions = dirty || setting.override;

  return (
    <div className="grid min-w-0 gap-3 px-4 py-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,260px)] sm:gap-8">
      {/* Left: what it is. */}
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium text-text-primary">{labelText}</span>
          {setting.override && (
            <span className="text-xs text-accent">
              {t("admin.system.overrideBadge", { defaultValue: "Personalizado" })}
            </span>
          )}
        </div>
        {hintText && (
          <p className="mt-1 text-[13px] leading-relaxed text-text-muted">{hintText}</p>
        )}
        {setting.restart_needed && setting.override ? (
          <p className="mt-1 text-xs text-warning">{t("admin.system.restartHint")}</p>
        ) : !setting.override && setting.default ? (
          <p className="mt-1 text-xs text-text-muted">
            {t("admin.system.currentDefault", { value: prettyValue(setting.default, t) })}
          </p>
        ) : null}
        {setting.key === "playback.force_direct_play" && setting.effective === "true" && (
          <p role="alert" className="mt-2 text-xs text-error">
            {t("admin.system.forceDirectPlayActiveWarning", {
              defaultValue:
                "Transcodificación deshabilitada para todos los clientes. Si un reproductor no decodifica un archivo, la reproducción fallará sin fallback.",
            })}
          </p>
        )}
      </div>

      {/* Right: the control, and Save / Reset only when relevant. */}
      <div className="flex min-w-0 flex-col gap-2 sm:items-stretch">
        {isMultiEnum ? (
          <select
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            aria-label={labelText}
            className="w-full rounded-md border border-border bg-bg-base px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/30"
            disabled={isSaving || isResetting}
          >
            {setting.allowed_values!.map((v) => (
              <option key={v} value={v}>
                {prettyValue(v, t)}
              </option>
            ))}
          </select>
        ) : isLockedEnum ? (
          <p
            className="py-2 text-sm text-text-secondary"
            title={t("admin.system.singleOptionHint", {
              defaultValue: "Solo hay una opción disponible — se aplicará automáticamente.",
            })}
          >
            {prettyValue(draft, t)}{" "}
            <span className="text-xs text-text-muted">
              {t("admin.system.singleOptionLabel", { defaultValue: "(única opción detectada)" })}
            </span>
          </p>
        ) : (
          <Input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder={setting.default || t("admin.system.unset")}
            error={errorMsg}
            aria-label={labelText}
            disabled={isSaving || isResetting}
          />
        )}

        {showActions && (
          <div className="flex flex-wrap items-center justify-end gap-2">
            {setting.override && (
              <Button
                size="sm"
                variant="ghost"
                onClick={onReset}
                disabled={isSaving || isResetting}
                isLoading={isResetting}
              >
                {t("admin.system.resetToDefault")}
              </Button>
            )}
            {dirty && (
              <Button
                size="sm"
                onClick={onSave}
                disabled={!canSave}
                isLoading={isSaving}
                title={
                  draftEmpty
                    ? t("admin.system.emptyDraftHint", {
                        defaultValue: "Para borrar el valor usa 'Por defecto'.",
                      })
                    : undefined
                }
              >
                {t("admin.system.save")}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

// prettyValue renders the wire-format value with operator-friendly
// labels for well-known tokens. Booleans become Activado /
// Desactivado; everything else passes through. Centralised so the
// dropdown, the locked-enum readout, and the "Por defecto: X"
// footer all read the same.
function prettyValue(
  value: string,
  t: TFunction,
): string {
  if (value === "true")
    return t("admin.system.boolEnabled", { defaultValue: "Activado" });
  if (value === "false")
    return t("admin.system.boolDisabled", { defaultValue: "Desactivado" });
  return value;
}

// settingI18nKey maps the dotted backend key to a translation slug —
// `server.base_url` → `serverBaseURL`, etc. Centralised so adding a
// new whitelisted key is just a label/hint pair in the i18n files.
function settingI18nKey(backendKey: string): string {
  switch (backendKey) {
    case "server.base_url":
      return "serverBaseURL";
    case "hardware_acceleration.enabled":
      return "hwAccelEnabled";
    case "hardware_acceleration.preferred":
      return "hwAccelPreferred";
    case "playback.force_direct_play":
      return "forceDirectPlay";
    case "streaming.max_transcode_sessions":
      return "maxTranscodeSessions";
    case "streaming.max_transcode_sessions_per_user":
      return "maxTranscodeSessionsPerUser";
    case "streaming.transcode_preset":
      return "transcodePreset";
    default:
      return backendKey.replace(/[^a-zA-Z0-9]+/g, "_");
  }
}

// settingFallbackLabel ships a sensible default in case the
// translation file is out of sync — better than the raw key showing
// in the UI on a fresh setting addition.
function settingFallbackLabel(backendKey: string): string {
  return backendKey;
}
