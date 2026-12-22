// Helpers shared by the invite / join cards.

import { ApiError } from "@/api/types";
import type { TFunction } from "i18next";

/** True for anything that looks like a pasted HubPlay invite link. */
export function looksLikeInviteLink(text: string): boolean {
  return /https?:\/\/\S+\/join#hp1\./i.test(text);
}

/** Plain-language explanation for every pairing failure code. */
export function inviteErrorMessage(err: unknown, t: TFunction): string {
  const code = err instanceof ApiError ? err.code : "";
  switch (code) {
    case "INVITE_LINK_INVALID":
      return t("admin.federation.link.errInvalid", {
        defaultValue: "Esto no parece un enlace de invitación de HubPlay. Pide a tu amigo que te lo vuelva a enviar.",
      });
    case "INVITE_LINK_UNSAFE_URL":
      return t("admin.federation.link.errUnsafe", {
        defaultValue: "La invitación apunta a una dirección que no se puede usar.",
      });
    case "PEER_KEY_MISMATCH":
      return t("admin.federation.link.errKey", {
        defaultValue:
          "Por seguridad no se ha conectado: quien respondió no es el servidor que creó la invitación. Pide un enlace nuevo.",
      });
    case "PEER_UNREACHABLE":
      return t("admin.federation.link.errUnreachable", {
        defaultValue:
          "No se puede llegar al servidor de tu amigo. Puede que esté apagado o que no sea accesible desde Internet.",
      });
    case "INVITE_EXPIRED":
      return t("admin.federation.link.errExpired", {
        defaultValue: "La invitación ha caducado (duran 24 horas). Pide una nueva.",
      });
    case "INVITE_ALREADY_USED":
      return t("admin.federation.link.errUsed", {
        defaultValue: "Esta invitación ya se usó. Cada enlace sirve una sola vez; pide uno nuevo.",
      });
    case "INVITE_NOT_FOUND":
      return t("admin.federation.link.errNotFound", {
        defaultValue: "El otro servidor no reconoce esta invitación. Pide una nueva.",
      });
    case "PEER_ALREADY_PAIRED":
      return t("admin.federation.link.errAlready", {
        defaultValue: "Ya estáis conectados. Si uno de los dos desconectó al otro, desconectadlo también en el otro servidor y repetid la invitación.",
      });
    case "INVITE_IS_OWN":
      return t("admin.federation.link.errOwn", {
        defaultValue:
          "Este enlace lo has creado tú. Envíaselo a tu amigo para que lo pegue en su HubPlay.",
      });
    default:
      return t("admin.federation.link.errGeneric", {
        defaultValue: "No se ha podido conectar. Inténtalo de nuevo en un momento.",
      });
  }
}
