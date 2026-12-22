import { useTranslation } from "react-i18next";
import type { IPTVSourceType } from "@/api/types";
import { Input } from "@/components/common";
import { GlassCheckbox } from "@/components/common/GlassToggle";
import { parseXtreamURL, type SourceFieldsState } from "./liveTvFormState";

interface TabsProps<T extends string> {
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
}

/** Selector del tipo de fuente. */
export function SourceTabs<T extends string>({ value, options, onChange }: TabsProps<T>) {
  const { t } = useTranslation();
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
          aria-selected={value === o.value}
          onClick={() => onChange(o.value)}
          className={[
            "flex-1 rounded-(--radius-sm) px-3 py-1.5 text-xs font-medium whitespace-nowrap transition-colors",
            value === o.value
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
  /** Al editar, la contraseña vacía conserva la guardada. */
  keepsPassword?: boolean;
}

/** Los campos de cada tipo de fuente: los usan el alta y la edición. */
export function SourceFields({ type, value, onChange, keepsPassword = false }: FieldsProps) {
  const { t } = useTranslation();

  if (type === "m3u") {
    return (
      <Input
        label={t("admin.libraries.m3uUrl", { defaultValue: "URL M3U" })}
        placeholder="https://ejemplo.com/playlist.m3u"
        value={value.m3uURL}
        onChange={(e) => onChange({ m3uURL: e.target.value })}
        required
      />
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
  const hint = {
    m3u: t("admin.libraries.epgURLHint", {
      defaultValue: "Si el M3U trae url-tvg en su cabecera, se auto-detecta.",
    }),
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
