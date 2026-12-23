import { useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { User } from "@/api/types";
import { useAllLibraries, useSetUserLibraryAccess, useUserLibraryAccess } from "@/api/hooks";
import { Button, Modal, Skeleton } from "@/components/common";
import { LibraryAccessCheckboxes } from "../LibraryAccessCheckboxes";

interface Props {
  user: User;
  users: User[];
  onClose: () => void;
}

// Los permisos son del hogar: para un perfil se editan los de su cuenta
// principal (owner_id), que es a quien se guardan.
export function LibraryAccessDialog({ user, users, onClose }: Props) {
  const { t } = useTranslation();
  const { data: libraries = [] } = useAllLibraries();
  const { data: access, isFetching, error } = useUserLibraryAccess(user.id);
  const save = useSetUserLibraryAccess();

  // Borrador local: no se pisa si la consulta se refresca mientras se edita.
  // Sembrarlo con lo que quedaba en caché haría que guardar deshiciera un
  // cambio más nuevo.
  const [draft, setDraft] = useState<string[] | null>(null);
  if (access && !isFetching && draft === null) setDraft(access.library_ids);

  const owner = users.find((u) => u.id === access?.owner_id);

  return (
    <Modal
      isOpen
      onClose={onClose}
      title={t("admin.users.libraryAccessModalTitle", { defaultValue: "Bibliotecas accesibles" })}
    >
      <div className="flex flex-col gap-4">
        {error && !access ? (
          <p role="alert" className="text-sm text-error">
            {error.message}
          </p>
        ) : !access || draft === null ? (
          <Skeleton className="h-32 w-full" />
        ) : (
          <>
            {access.is_inherited && (
              <p className="text-xs text-text-muted">
                <Trans
                  i18nKey="admin.users.libraryAccessInheritedNotice"
                  defaults="Editas el acceso del titular del hogar <strong>{{owner}}</strong>. Todos los perfiles bajo esa cuenta heredan el mismo set."
                  values={{ owner: owner?.display_name ?? owner?.username ?? access.owner_id }}
                  components={{ strong: <strong className="text-text-primary" /> }}
                />
              </p>
            )}
            <LibraryAccessCheckboxes libraries={libraries} selectedIds={draft} onChange={setDraft} />
            {save.error && <p className="text-xs text-error">{save.error.message}</p>}
            <div className="flex justify-end gap-3">
              <Button variant="secondary" onClick={onClose}>
                {t("common.cancel")}
              </Button>
              <Button
                onClick={() =>
                  save.mutate({ userId: access.owner_id, libraryIds: draft }, { onSuccess: onClose })
                }
                isLoading={save.isPending}
              >
                {t("common.save")}
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
