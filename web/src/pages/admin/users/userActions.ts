import type { TFunction } from "i18next";
import { KeyRound, Library as LibraryIcon, Trash2, Tv, Upload, UserPlus } from "lucide-react";
import type { User } from "@/api/types";
import type { KebabMenuItem } from "@/components/common";
import type { UserDialog } from "./UserDialogs";

/** Menú "⋯" de cada usuario, igual en móvil y escritorio. `locked`: no puede gestionar esa cuenta. */
export function userActions(
  user: User,
  isSelf: boolean,
  locked: boolean,
  open: (dialog: UserDialog) => void,
  t: TFunction,
): KebabMenuItem[] {
  if (locked) return [];
  const isProfile = !!user.parent_user_id;
  return [
    {
      label: t("admin.users.addProfile", { defaultValue: "+ Perfil" }),
      icon: UserPlus,
      onClick: () => open({ kind: "profile", user }),
      hidden: isProfile,
      hint: t("admin.users.addProfileHint", { defaultValue: "Crear perfil hijo bajo esta cuenta" }),
    },
    {
      label: user.has_pin
        ? t("admin.users.pinChange", { defaultValue: "Cambiar PIN" })
        : t("admin.users.pinSetCta", { defaultValue: "Poner PIN" }),
      icon: KeyRound,
      onClick: () => open({ kind: "pin", user }),
      hint: t("admin.users.pinHint", { defaultValue: "Configurar PIN del perfil" }),
    },
    {
      label: t("admin.users.libraryAccessAction", { defaultValue: "Bibliotecas" }),
      icon: LibraryIcon,
      onClick: () => open({ kind: "access", user }),
      hint: isProfile
        ? t("admin.users.libraryAccessProfileHint", {
            defaultValue: "Editar las bibliotecas del hogar (hereda del titular).",
          })
        : t("admin.users.libraryAccessHint", { defaultValue: "Qué bibliotecas ve este hogar." }),
    },
    {
      label: t("admin.users.uploadAction"),
      icon: Upload,
      onClick: () => open({ kind: "upload", user }),
      hidden: isProfile || !!user.is_owner,
      hint: t("admin.users.uploadHint"),
    },
    {
      label: t("admin.users.iptvPersonalAction", { defaultValue: "Lista IPTV personal" }),
      icon: Tv,
      onClick: () => open({ kind: "iptv", user }),
      hidden: isProfile,
      hint: t("admin.users.iptvPersonalHint", {
        defaultValue: "Crea una biblioteca livetv visible solo para este usuario.",
      }),
    },
    {
      label: t("admin.users.resetPassword", { defaultValue: "Reiniciar contraseña" }),
      onClick: () => open({ kind: "reset", user }),
      hidden: isProfile || isSelf || !!user.is_primary,
      hint: t("admin.users.resetPasswordHint", { defaultValue: "Generar contraseña temporal nueva" }),
    },
    {
      label: t("common.delete"),
      icon: Trash2,
      danger: true,
      disabled: isSelf || !!user.is_primary,
      hint: user.is_primary
        ? t("admin.users.primaryDeleteHint", { defaultValue: "La cuenta principal no se puede eliminar." })
        : undefined,
      onClick: () => open({ kind: "delete", user }),
    },
  ];
}
