import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { useCreateUser, useAllLibraries, useMe } from "@/api/hooks";
import { Button, Input, Modal } from "@/components/common";
import { LibraryAccessCheckboxes } from "../LibraryAccessCheckboxes";
import type { UserDialog } from "./UserDialogs";
import { GlassCheckbox } from "@/components/common/GlassToggle";
import { GlassSelect } from "@/components/common/GlassSelect";

interface Props {
  onClose: () => void;
  onPassword: (dialog: UserDialog) => void;
}

export function AddUserDialog({ onClose, onPassword }: Props) {
  const { t } = useTranslation();
  const createUser = useCreateUser();
  const { data: libraries = [] } = useAllLibraries();

  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  // Lo normal es generarla: el admin solo copia la que le enseñamos.
  const [autoGenerate, setAutoGenerate] = useState(true);
  const [displayName, setDisplayName] = useState("");
  const { data: me } = useMe();
  const [role, setRole] = useState("user");
  // Todas marcadas por defecto; si las bibliotecas llegan tarde, se marcan al llegar.
  const [grantIds, setGrantIds] = useState(() => libraries.map((l) => l.id));
  const [seeded, setSeeded] = useState(libraries.length > 0);
  if (!seeded && libraries.length > 0) {
    setSeeded(true);
    setGrantIds(libraries.map((l) => l.id));
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    const name = username.trim();
    if (!name || (!autoGenerate && !password.trim())) return;
    createUser.mutate(
      {
        username: name,
        // Sin contraseña el servidor genera una temporal.
        password: autoGenerate ? undefined : password,
        display_name: displayName.trim() || undefined,
        role,
        grant_library_ids: grantIds.length > 0 ? grantIds : undefined,
      },
      {
        onSuccess: (resp) => {
          if (resp.generated_password) {
            onPassword({ kind: "password", username: name, password: resp.generated_password, created: true });
          } else {
            onClose();
          }
        },
      },
    );
  }

  return (
    <Modal isOpen onClose={onClose} title={t("admin.users.addUser")}>
      <form onSubmit={submit} className="flex flex-col gap-4">
        <Input
          label={t("admin.users.username")}
          placeholder={t("admin.users.usernamePlaceholder")}
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          required
        />

        <label className="flex cursor-pointer select-none items-start gap-2 text-sm text-text-secondary">
          <GlassCheckbox
            className="mt-0.5"
            checked={autoGenerate}
            onChange={(e) => setAutoGenerate(e.target.checked)}
          />
          <span>
            <span className="block font-medium text-text-primary">
              {t("admin.users.autoGeneratePassword", { defaultValue: "Generar contraseña automáticamente" })}
            </span>
            <span className="block text-xs text-text-muted">
              {t("admin.users.autoGenerateHint", {
                defaultValue:
                  "Te enseñaremos la contraseña una sola vez. El usuario tendrá que cambiarla al iniciar sesión.",
              })}
            </span>
          </span>
        </label>

        {!autoGenerate && (
          <Input
            label={t("admin.users.password")}
            type="password"
            placeholder={t("admin.users.passwordPlaceholder")}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            minLength={8}
          />
        )}

        <Input
          label={t("admin.users.displayName")}
          placeholder={t("admin.users.displayNamePlaceholder")}
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
        />

        {/* Solo el propietario crea admins. */}
        {me?.is_owner && (
          <div className="flex flex-col gap-1.5">
            <label htmlFor="user-role" className="text-sm font-medium text-text-secondary">
              {t("admin.users.role")}
            </label>
            <GlassSelect
              id="user-role"
              value={role}
              onChange={setRole}
              label={t("admin.users.role")}
              className="w-full"
              options={[
                { value: "user", label: t("admin.users.roleUser") },
                { value: "admin", label: t("admin.users.roleAdmin") },
              ]}
            />
          </div>
        )}

        <div className="flex flex-col gap-1.5">
          <span className="text-sm font-medium text-text-secondary">
            {t("admin.users.libraryAccessSectionLabel", { defaultValue: "Bibliotecas accesibles" })}
          </span>
          <p className="text-xs text-text-muted">
            {t("admin.users.libraryAccessSectionHint", {
              defaultValue:
                "Por defecto, el nuevo usuario ve todas las bibliotecas existentes. Desmarca las que no quieras que vea.",
            })}
          </p>
          <LibraryAccessCheckboxes libraries={libraries} selectedIds={grantIds} onChange={setGrantIds} />
        </div>

        {createUser.error && <p className="text-xs text-error">{createUser.error.message}</p>}

        <div className="flex justify-end gap-3 pt-2">
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" isLoading={createUser.isPending}>
            {t("common.create")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
