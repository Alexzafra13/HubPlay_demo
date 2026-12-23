import { useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { User } from "@/api/types";
import { useCreatePersonalIPTVLibrary, useRefreshM3U } from "@/api/hooks";
import { Button, Input, Modal } from "@/components/common";
import { LiveTvFormFields } from "../librariesAdmin/LiveTvFormFields";
import { makeInitialLiveTvFormState, resolveLiveTvForm } from "../librariesAdmin/liveTvFormState";

interface Props {
  user: User;
  onClose: () => void;
}

/** Biblioteca livetv que solo ve este usuario (y su hogar). Usa el mismo formulario que /admin/libraries. */
export function PersonalIptvDialog({ user, onClose }: Props) {
  const { t } = useTranslation();
  const create = useCreatePersonalIPTVLibrary();
  // Primera carga del M3U sin esperar a la tarea programada.
  const refreshM3U = useRefreshM3U();
  const displayName = user.display_name || user.username;

  const [name, setName] = useState(() =>
    t("admin.users.iptvPersonalDefaultName", { defaultValue: "Lista de {{name}}", name: displayName }),
  );
  const [live, setLive] = useState(makeInitialLiveTvFormState);
  const [error, setError] = useState<string | null>(null);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError(t("admin.users.iptvPersonalNameRequired", { defaultValue: "Indica un nombre para la lista." }));
      return;
    }
    const resolved = resolveLiveTvForm(live, t);
    if (!resolved.ok) {
      setError(resolved.error);
      return;
    }
    setError(null);
    create.mutate(
      {
        userId: user.id,
        name: name.trim(),
        source: resolved.payload.source,
        playlist: resolved.payload.playlist,
        epgUrl: resolved.payload.epg_url,
        languageFilter: resolved.payload.language_filter,
        tlsInsecure: resolved.payload.tls_insecure,
      },
      {
        onSuccess: (lib) => {
          refreshM3U.mutate(lib.id);
          onClose();
        },
      },
    );
  }

  return (
    <Modal
      isOpen
      onClose={onClose}
      title={t("admin.users.iptvPersonalModalTitle", { defaultValue: "Lista IPTV personal" })}
    >
      <form onSubmit={submit} className="flex flex-col gap-4">
        <p className="text-xs text-text-muted">
          <Trans
            i18nKey="admin.users.iptvPersonalModalHint"
            defaults="Solo <strong>{{name}}</strong> y los miembros de su hogar verán esta lista. Para el resto de cuentas, sigue siendo invisible."
            values={{ name: displayName }}
            components={{ strong: <strong className="text-text-primary" /> }}
          />
        </p>
        <Input
          label={t("admin.users.iptvPersonalName", { defaultValue: "Nombre" })}
          placeholder={t("admin.users.iptvPersonalNamePlaceholder", { defaultValue: "Lista de Juan" })}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
            setError(null);
          }}
          required
        />
        <LiveTvFormFields
          value={live}
          onChange={(updater) => {
            setLive(updater);
            setError(null);
          }}
        />
        {error && (
          <p
            role="alert"
            className="rounded-(--radius-sm) border border-error/40 bg-error-soft px-3 py-2 text-xs text-error"
          >
            {error}
          </p>
        )}
        {create.error && <p className="text-xs text-error">{create.error.message}</p>}
        <div className="flex justify-end gap-3 pt-1">
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" isLoading={create.isPending}>
            {t("admin.users.iptvPersonalSubmit", { defaultValue: "Crear lista" })}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
