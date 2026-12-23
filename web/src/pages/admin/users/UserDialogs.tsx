import { useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { User } from "@/api/types";
import { useCreateProfile, useDeleteUser, useResetUserPassword, useSetUserPIN } from "@/api/hooks";
import { Button, CopyTextButton, Input, Modal } from "@/components/common";
import { AddUserDialog } from "./AddUserDialog";
import { LibraryAccessDialog } from "./LibraryAccessDialog";
import { PersonalIptvDialog } from "./PersonalIptvDialog";
import { UploadDialog } from "./UploadDialog";

export type UserDialog =
  | { kind: "add" }
  | { kind: "profile" | "pin" | "access" | "upload" | "iptv" | "reset" | "delete"; user: User }
  | { kind: "password"; username: string; password: string; created: boolean };

interface Props {
  dialog: UserDialog | null;
  users: User[];
  onChange: (dialog: UserDialog | null) => void;
}

/** El modal abierto. Se monta solo mientras está abierto, así su estado empieza limpio. */
export function UserDialogs({ dialog, users, onChange }: Props) {
  const close = () => onChange(null);
  switch (dialog?.kind) {
    case undefined:
      return null;
    case "add":
      return <AddUserDialog onClose={close} onPassword={onChange} />;
    case "access":
      return <LibraryAccessDialog user={dialog.user} users={users} onClose={close} />;
    case "upload":
      return <UploadDialog user={dialog.user} onClose={close} />;
    case "iptv":
      return <PersonalIptvDialog user={dialog.user} onClose={close} />;
    case "profile":
      return <AddProfileDialog user={dialog.user} onClose={close} />;
    case "pin":
      return <PinDialog user={dialog.user} onClose={close} />;
    case "delete":
      return <DeleteDialog user={dialog.user} onClose={close} />;
    case "reset":
      return <ResetPasswordDialog user={dialog.user} onClose={close} onPassword={onChange} />;
    case "password":
      return <GeneratedPasswordDialog {...dialog} onClose={close} />;
  }
}

const strong = { strong: <strong className="text-text-primary" /> };

function Actions({ children }: { children: ReactNode }) {
  return <div className="flex justify-end gap-3">{children}</div>;
}

function ErrorText({ error }: { error: Error | null }) {
  return error ? <p className="text-xs text-error">{error.message}</p> : null;
}

function AddProfileDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const createProfile = useCreateProfile();
  const [name, setName] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    createProfile.mutate({ parentUserId: user.id, displayName: name.trim() }, { onSuccess: onClose });
  }

  return (
    <Modal isOpen onClose={onClose} title={t("admin.users.addProfileTitle", { defaultValue: "Añadir perfil" })} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <p className="text-sm text-text-secondary">
          <Trans
            i18nKey="admin.users.addProfileHelper"
            values={{ name: user.username }}
            defaults="Esta persona compartirá el inicio de sesión de <strong>{{name}}</strong>. Cada miembro tiene sus propios favoritos, su historial y, si quieres, su PIN o un límite de edad."
            components={strong}
          />
        </p>
        <Input
          label={t("admin.users.profileName", { defaultValue: "Nombre del miembro" })}
          placeholder={t("admin.users.profileNamePlaceholder", { defaultValue: "Pedro" })}
          value={name}
          onChange={(e) => setName(e.target.value)}
          required
        />
        <ErrorText error={createProfile.error} />
        <Actions>
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" isLoading={createProfile.isPending}>
            {t("common.create")}
          </Button>
        </Actions>
      </form>
    </Modal>
  );
}

function PinDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const setPin = useSetUserPIN();
  const [pin, setPinValue] = useState("");
  const [error, setError] = useState<string | null>(null);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (pin !== "" && !/^\d{4}$/.test(pin)) {
      setError(t("admin.users.pinValidation", { defaultValue: "El PIN debe ser exactamente 4 dígitos." }));
      return;
    }
    setError(null);
    setPin.mutate({ userId: user.id, pin }, { onSuccess: onClose, onError: (err) => setError(err.message) });
  }

  return (
    <Modal isOpen onClose={onClose} title={t("admin.users.pinModalTitle", { defaultValue: "PIN del perfil" })} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <p className="text-sm text-text-secondary">
          {t("admin.users.pinModalHint", {
            defaultValue:
              "Escribe un PIN de 4 dígitos o déjalo vacío para quitarlo. El PIN se pide al elegir el perfil en la pantalla de selección.",
          })}
        </p>
        <input
          type="tel"
          inputMode="numeric"
          pattern="[0-9]*"
          maxLength={4}
          value={pin}
          onChange={(e) => setPinValue(e.target.value.replace(/[^0-9]/g, "").slice(0, 4))}
          placeholder="••••"
          aria-label={t("admin.users.pinModalTitle", { defaultValue: "PIN del perfil" })}
          className="w-32 self-center rounded-lg border border-border bg-bg-card px-4 py-2.5 text-center font-mono text-2xl tracking-[0.6em] text-text-primary focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/30"
        />
        {error && <p className="text-center text-xs text-error">{error}</p>}
        <Actions>
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" isLoading={setPin.isPending}>
            {pin === ""
              ? t("admin.users.pinClearCta", { defaultValue: "Quitar PIN" })
              : t("common.save", { defaultValue: "Guardar" })}
          </Button>
        </Actions>
      </form>
    </Modal>
  );
}

function DeleteDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const deleteUser = useDeleteUser();
  return (
    <Modal isOpen onClose={onClose} title={t("admin.users.deleteUser")} size="sm">
      <div className="flex flex-col gap-4">
        <p className="text-sm text-text-secondary">
          <Trans i18nKey="admin.users.deleteConfirm" values={{ name: user.username }} components={strong} />
        </p>
        <ErrorText error={deleteUser.error} />
        <Actions>
          <Button variant="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="danger"
            isLoading={deleteUser.isPending}
            onClick={() => deleteUser.mutate(user.id, { onSuccess: onClose })}
          >
            {t("common.delete")}
          </Button>
        </Actions>
      </div>
    </Modal>
  );
}

// Cierra todas sus sesiones: tendrá que entrar con la temporal y cambiarla.
function ResetPasswordDialog({
  user,
  onClose,
  onPassword,
}: {
  user: User;
  onClose: () => void;
  onPassword: (dialog: UserDialog) => void;
}) {
  const { t } = useTranslation();
  const reset = useResetUserPassword();
  return (
    <Modal
      isOpen
      onClose={onClose}
      title={t("admin.users.resetPassword", { defaultValue: "Reiniciar contraseña" })}
      size="sm"
    >
      <div className="flex flex-col gap-4">
        <p className="text-sm text-text-secondary">
          <Trans
            i18nKey="admin.users.resetConfirm"
            values={{ name: user.username }}
            defaults="Se generará una contraseña temporal para <strong>{{name}}</strong>. Sus sesiones activas se cerrarán y tendrá que cambiar la contraseña al volver a entrar."
            components={strong}
          />
        </p>
        <ErrorText error={reset.error} />
        <Actions>
          <Button variant="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="danger"
            isLoading={reset.isPending}
            onClick={() =>
              reset.mutate(user.id, {
                onSuccess: (resp) =>
                  onPassword({
                    kind: "password",
                    username: user.username,
                    password: resp.generated_password,
                    created: false,
                  }),
              })
            }
          >
            {t("admin.users.resetPasswordConfirmCta", { defaultValue: "Sí, reiniciar" })}
          </Button>
        </Actions>
      </div>
    </Modal>
  );
}

// La contraseña solo vive en este estado: al cerrar ya no se puede recuperar.
function GeneratedPasswordDialog({
  username,
  password,
  created,
  onClose,
}: {
  username: string;
  password: string;
  created: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Modal
      isOpen
      onClose={onClose}
      title={
        created
          ? t("admin.users.generatedPasswordCreatedTitle", { defaultValue: "Usuario creado" })
          : t("admin.users.generatedPasswordResetTitle", { defaultValue: "Contraseña reiniciada" })
      }
      size="sm"
    >
      <div className="flex flex-col gap-4">
        <p className="text-sm text-text-secondary">
          <Trans
            i18nKey="admin.users.generatedPasswordHint"
            values={{ username }}
            defaults="Comparte esta contraseña con <strong>{{username}}</strong>. La verás solo una vez. Cuando inicie sesión se le pedirá que la cambie."
            components={strong}
          />
        </p>
        <div className="flex items-center gap-2 rounded-(--radius-md) border border-border bg-bg-elevated px-3 py-2 font-mono text-sm text-text-primary">
          <span className="flex-1 select-all break-all">{password}</span>
          <CopyTextButton text={password} />
        </div>
        <div className="flex justify-end">
          <Button onClick={onClose}>{t("common.close", { defaultValue: "Cerrar" })}</Button>
        </div>
      </div>
    </Modal>
  );
}
