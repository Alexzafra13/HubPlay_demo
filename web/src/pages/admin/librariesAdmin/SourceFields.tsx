import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { IPTVSourceType } from "@/api/types";
import { Button, Input } from "@/components/common";
import { GlassCheckbox } from "@/components/common/GlassToggle";
import { looksLikeM3U, parseXtreamURL, type SourceFieldsState } from "./liveTvFormState";

interface TabsProps<T extends string> {
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
}

/** Selector del tipo de fuente. El archivo va dentro de la pestaña M3U. */
export function SourceTabs<T extends string>({ value, options, onChange }: TabsProps<T>) {
  const { t } = useTranslation();
  const active = value === "m3u_file" ? "m3u" : value;
  return (
    <div
      role="tablist"
      aria-label={t("admin.libraries.livetvSource", { defaultValue: "Fuente" })}
      className="grid grid-cols-2 gap-1 rounded-(--radius-md) border border-border bg-bg-surface p-1 sm:flex"
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="tab"
          aria-selected={active === o.value}
          onClick={() => onChange(o.value)}
          className={[
            "flex-1 rounded-(--radius-sm) px-3 py-1.5 text-xs font-medium whitespace-nowrap transition-colors",
            active === o.value
              ? "bg-accent/15 text-accent"
              : "text-text-secondary hover:text-text-primary",
          ].join(" ")}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

interface FieldsProps {
  type: IPTVSourceType;
  value: SourceFieldsState;
  onChange: (patch: Partial<SourceFieldsState>) => void;
  /** M3U: por URL o subiendo el archivo. */
  onTypeChange: (type: IPTVSourceType) => void;
  /** Al editar, el tipo guardado: su contraseña o su archivo se conservan. */
  saved?: IPTVSourceType;
}

/** Los campos de cada tipo de fuente: los usan el alta y la edición. */
export function SourceFields(props: FieldsProps) {
  const { t } = useTranslation();
  const { type, value, onChange } = props;
  return (
    <>
      <OwnFields {...props} />
      {type !== "hdhomerun" && (
        <Input
          label={t("admin.libraries.userAgent", { defaultValue: "User-Agent (opcional)" })}
          placeholder="VLC/3.0.20 LibVLC/3.0.20"
          hint={t("admin.libraries.userAgentHint", {
            defaultValue: "Solo si tu proveedor lo pide. Si la lista ya lo trae, se usa el de la lista.",
          })}
          value={value.userAgent}
          onChange={(e) => onChange({ userAgent: e.target.value })}
        />
      )}
    </>
  );
}

function OwnFields({ type, value, onChange, onTypeChange, saved }: FieldsProps) {
  const { t } = useTranslation();
  const keepsPassword = saved === "xtream";

  if (type === "m3u" || type === "m3u_file") {
    return (
      <div className="flex flex-col gap-3">
        <div
          role="radiogroup"
          aria-label={t("admin.libraries.m3uFrom", { defaultValue: "De dónde sale la lista" })}
          className="flex gap-4 text-sm text-text-secondary"
        >
          {(
            [
              ["m3u", t("admin.libraries.m3uByUrl", { defaultValue: "Por URL" })],
              ["m3u_file", t("admin.libraries.m3uByFile", { defaultValue: "Subir archivo" })],
            ] as const
          ).map(([v, label]) => (
            <label key={v} className="flex items-center gap-2">
              <input
                type="radio"
                name="m3u-from"
                className="accent-accent"
                checked={type === v}
                onChange={() => onTypeChange(v)}
              />
              {label}
            </label>
          ))}
        </div>
        {type === "m3u" ? (
          <Input
            label={t("admin.libraries.m3uUrl", { defaultValue: "URL M3U" })}
            placeholder="https://ejemplo.com/playlist.m3u"
            value={value.m3uURL}
            onChange={(e) => onChange({ m3uURL: e.target.value })}
            required
          />
        ) : (
          <PlaylistFile
            file={value.m3uFile}
            hasSaved={saved === "m3u_file"}
            onPick={(m3uFile) => onChange({ m3uFile })}
          />
        )}
      </div>
    );
  }

  if (type === "hdhomerun") {
    return (
      <Input
        label={t("admin.libraries.tunerUrl", { defaultValue: "Dirección del sintonizador" })}
        placeholder="http://192.168.1.50:9995"
        hint={t("admin.libraries.tunerUrlHint", {
          defaultValue: "La IP del aparato en tu red, con su puerto si tiene uno.",
        })}
        value={value.tunerURL}
        onChange={(e) => onChange({ tunerURL: e.target.value })}
        required
      />
    );
  }

  return (
    <>
      <Input
        label={t("admin.libraries.xtreamServer", { defaultValue: "Servidor" })}
        placeholder="http://servidor.com:8080"
        hint={t("admin.libraries.xtreamServerHint", {
          defaultValue: "Si pegas la URL completa de tu lista, se rellena todo solo.",
        })}
        value={value.baseURL}
        onChange={(e) => onChange(parseXtreamURL(e.target.value) ?? { baseURL: e.target.value })}
        required
      />
      <div className="grid gap-3 sm:grid-cols-2">
        <Input
          label={t("admin.libraries.xtreamUser", { defaultValue: "Usuario" })}
          autoComplete="off"
          value={value.username}
          onChange={(e) => onChange({ username: e.target.value })}
          required
        />
        <Input
          label={t("admin.libraries.xtreamPassword", { defaultValue: "Contraseña" })}
          type="password"
          autoComplete="new-password"
          placeholder={
            keepsPassword
              ? t("admin.libraries.xtreamPasswordKeep", { defaultValue: "Sin cambios" })
              : undefined
          }
          value={value.password}
          onChange={(e) => onChange({ password: e.target.value })}
          required={!keepsPassword}
        />
      </div>
      <label className="flex items-start gap-2 text-sm text-text-secondary">
        <GlassCheckbox
          className="mt-0.5"
          checked={value.xtreamVOD}
          onChange={(e) => onChange({ xtreamVOD: e.target.checked })}
        />
        <span>
          {t("admin.libraries.xtreamVOD")}
          <span className="block text-[11px] leading-snug text-text-muted">{t("admin.libraries.xtreamVODHint")}</span>
        </span>
      </label>
      <label className="flex items-start gap-2 text-sm text-text-secondary">
        <GlassCheckbox
          className="mt-0.5"
          checked={value.xtreamFormat === "m3u_plus"}
          onChange={(e) => onChange({ xtreamFormat: e.target.checked ? "m3u_plus" : "api" })}
        />
        <span>
          {t("admin.libraries.xtreamM3uPlus", { defaultValue: "Pedir la lista m3u_plus" })}
          <span className="block text-[11px] leading-snug text-text-muted">
            {t("admin.libraries.xtreamM3uPlusHint", {
              defaultValue: "Solo si la prueba de conexión falla: hay proveedores sin la API de Xtream.",
            })}
          </span>
        </span>
      </label>
    </>
  );
}

function PlaylistFile({
  file,
  hasSaved,
  onPick,
}: {
  file: File | null;
  hasSaved: boolean;
  onPick: (f: File) => void;
}) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const [bad, setBad] = useState(false);

  async function pick(f: File | undefined) {
    if (!f) return;
    const ok = await looksLikeM3U(f);
    setBad(!ok);
    if (ok) onPick(f);
  }

  let status = t("admin.libraries.m3uFileHint", {
    defaultValue: "El .m3u o .m3u8 que te pasó tu proveedor.",
  });
  if (file) status = file.name;
  else if (hasSaved)
    status = t("admin.libraries.m3uFileSaved", {
      defaultValue: "Ya hay un archivo. Elige otro para cambiarlo.",
    });

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center gap-3">
        {/* Sin accept: en iOS y Android .m3u no tiene tipo y saldría en gris. */}
        <input
          ref={input}
          type="file"
          className="hidden"
          aria-label={t("admin.libraries.m3uFile", { defaultValue: "Archivo M3U" })}
          onChange={(e) => {
            void pick(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
        <Button type="button" variant="secondary" onClick={() => input.current?.click()}>
          {t("admin.libraries.m3uFilePick", { defaultValue: "Elegir archivo" })}
        </Button>
        <span className="min-w-0 truncate text-sm text-text-secondary">{status}</span>
      </div>
      {bad && (
        <p role="alert" className="text-xs text-error">
          {t("admin.libraries.m3uFileBad", { defaultValue: "Ese archivo no es una lista M3U." })}
        </p>
      )}
    </div>
  );
}

/** Guía XMLTV, común a todos los tipos. */
export function EpgField({
  type,
  value,
  onChange,
}: {
  type: IPTVSourceType;
  value: string;
  onChange: (v: string) => void;
}) {
  const { t } = useTranslation();
  const m3uHint = t("admin.libraries.epgURLHint", {
    defaultValue: "Si el M3U trae url-tvg en su cabecera, se auto-detecta.",
  });
  const hint = {
    m3u: m3uHint,
    m3u_file: m3uHint,
    xtream: t("admin.libraries.epgXtreamHint", {
      defaultValue: "Vacía se usa la guía de tu cuenta.",
    }),
    hdhomerun: t("admin.libraries.epgTunerHint", {
      defaultValue: "El sintonizador no trae guía: pon una aquí o añádela después desde Gestionar.",
    }),
  }[type];
  return (
    <Input
      label={t("admin.libraries.epgUrl", { defaultValue: "URL EPG (opcional)" })}
      placeholder="https://ejemplo.com/epg.xml"
      hint={hint}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}
