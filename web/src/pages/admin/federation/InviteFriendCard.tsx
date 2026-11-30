// "Invitar a un amigo" — creates a single-use invite and gives the
// admin ONE thing to share: a link (plus its QR). The link carries
// the address, the code and the hash of our key, so the friend pastes
// it once and their server verifies it's really us.

import { useEffect, useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import QRCode from "qrcode";
import { AlertTriangle, Check, Copy, Share2, UserPlus } from "lucide-react";

import { useGenerateInvite, useListInvites } from "@/api/hooks/federation";
import type { FederationInvite } from "@/api/types";
import { AdminCard } from "@/components/admin/AdminCard";
import { Button } from "@/components/common";
import { useNowTick } from "@/hooks/useNowTick";
import { copyText } from "./inviteUi";

function useHoursLeft(expiresAt: string | undefined): number | null {
  const now = useNowTick(60_000);
  if (!expiresAt) return null;
  const ms = new Date(expiresAt).getTime() - now;
  return Math.max(0, Math.round(ms / 3_600_000));
}

export function InviteFriendCard() {
  const { t } = useTranslation();
  const invites = useListInvites();
  const generate = useGenerateInvite();
  const [fresh, setFresh] = useState<FederationInvite | null>(null);
  const [qr, setQr] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  // Show the newest still-valid invite so the link survives a reload.
  const invite =
    fresh ??
    [...(invites.data ?? [])].sort((a, b) => b.expires_at.localeCompare(a.expires_at))[0] ??
    null;
  const hoursLeft = useHoursLeft(invite?.expires_at);

  useEffect(() => {
    if (!invite?.link) return;
    let cancelled = false;
    QRCode.toString(invite.link, {
      type: "svg",
      margin: 1,
      errorCorrectionLevel: "M",
      color: { dark: "#0F172A", light: "#F8FAFC" },
    })
      .then((svg) => {
        if (!cancelled) setQr(svg);
      })
      .catch(() => {
        if (!cancelled) setQr(null);
      });
    return () => {
      cancelled = true;
    };
  }, [invite?.link]);

  const canShare = typeof navigator !== "undefined" && typeof navigator.share === "function";

  const handleCopy = async () => {
    if (!invite) return;
    if (await copyText(invite.link)) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    }
  };

  const handleShare = async () => {
    if (!invite) return;
    try {
      await navigator.share({
        title: t("admin.federation.invite.shareTitle", { defaultValue: "Invitación a mi HubPlay" }),
        text: t("admin.federation.invite.shareText", {
          defaultValue: "Pega este enlace en tu HubPlay, en Servidores amigos → Tengo una invitación:",
        }),
        url: invite.link,
      });
    } catch {
      // user cancelled the share sheet
    }
  };

  const create = () =>
    generate.mutate(undefined, {
      onSuccess: (inv) => {
        setFresh(inv);
        setCopied(false);
      },
    });

  return (
    <AdminCard
      title={t("admin.federation.invite.cardTitle", { defaultValue: "Invitar a un amigo" })}
      description={t("admin.federation.invite.cardHint", {
        defaultValue: "Crea un enlace y envíaselo por WhatsApp, Telegram o email.",
      })}
      footerHint={
        invite && hoursLeft !== null
          ? t("admin.federation.invite.validity", {
              defaultValue: "Caduca en {{hours}} h y solo sirve una vez.",
              hours: hoursLeft,
            })
          : t("admin.federation.invite.validityNone", {
              defaultValue: "Cada enlace caduca en 24 horas y solo sirve una vez.",
            })
      }
      footerActions={
        <Button
          size="sm"
          variant={invite ? "ghost" : "primary"}
          onClick={create}
          isLoading={generate.isPending}
        >
          <UserPlus className="size-3.5" aria-hidden="true" />
          {invite
            ? t("admin.federation.invite.createAnother", { defaultValue: "Crear otro enlace" })
            : t("admin.federation.invite.create", { defaultValue: "Crear invitación" })}
        </Button>
      }
    >
      {!invite ? (
        <ol className="flex flex-col gap-1.5 text-sm text-text-secondary">
          <li>
            1.{" "}
            {t("admin.federation.invite.step1", {
              defaultValue: "Pulsa «Crear invitación».",
            })}
          </li>
          <li>
            2.{" "}
            {t("admin.federation.invite.step2", {
              defaultValue: "Envía el enlace a tu amigo.",
            })}
          </li>
          <li>
            3.{" "}
            {t("admin.federation.invite.step3", {
              defaultValue: "Él lo pega en su HubPlay y listo: os aparecéis aquí.",
            })}
          </li>
        </ol>
      ) : (
        <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
          {qr && (
            <div
              className="mx-auto size-36 shrink-0 overflow-hidden rounded-[--radius-sm] bg-[#F8FAFC] p-1.5 sm:mx-0"
              role="img"
              aria-label={t("admin.federation.invite.qrLabel", {
                defaultValue: "Código QR de la invitación",
              })}
              // Generated locally by the qrcode lib from our own link.
              dangerouslySetInnerHTML={{ __html: qr }}
            />
          )}
          <div className="flex min-w-0 flex-1 flex-col gap-3">
            <input
              readOnly
              value={invite.link}
              onFocus={(e) => e.currentTarget.select()}
              aria-label={t("admin.federation.invite.linkLabel", { defaultValue: "Tu enlace de invitación" })}
              className="w-full min-w-0 truncate rounded-[--radius-md] border border-border bg-bg-base px-3 py-2 font-mono text-xs text-text-secondary"
            />
            <div className="flex flex-wrap gap-2">
              <Button size="sm" onClick={handleCopy}>
                {copied ? (
                  <Check className="size-3.5" aria-hidden="true" />
                ) : (
                  <Copy className="size-3.5" aria-hidden="true" />
                )}
                {copied
                  ? t("admin.federation.invite.copied", { defaultValue: "¡Copiado!" })
                  : t("admin.federation.invite.copy", { defaultValue: "Copiar enlace" })}
              </Button>
              {canShare && (
                <Button size="sm" variant="secondary" onClick={handleShare}>
                  <Share2 className="size-3.5" aria-hidden="true" />
                  {t("admin.federation.invite.share", { defaultValue: "Compartir" })}
                </Button>
              )}
            </div>
            {invite.reach === "local" ? (
              <p className="flex gap-2 rounded-[--radius-sm] border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning">
                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                <span>
                  {t("admin.federation.invite.localWarning", {
                    defaultValue:
                      "Este enlace usa una dirección de tu casa ({{host}}). Solo funcionará si tu amigo está en tu misma red.",
                    host: invite.base_url,
                  })}{" "}
                  <Link to="/admin/system/network" className="underline">
                    {t("admin.federation.invite.localFix", {
                      defaultValue: "Configurar la URL pública",
                    })}
                  </Link>
                </span>
              </p>
            ) : !invite.https ? (
              <p className="text-xs text-text-muted">
                {t("admin.federation.invite.httpNote", {
                  defaultValue:
                    "Tu servidor no usa HTTPS: la conexión entre servidores está firmada pero no cifrada. Recomendable activarlo.",
                })}
              </p>
            ) : null}
          </div>
        </div>
      )}
      {generate.isError && (
        <p role="alert" className="mt-3 text-xs text-error">
          {t("admin.federation.invite.createFailed", {
            defaultValue: "No se ha podido crear la invitación. Inténtalo de nuevo.",
          })}
        </p>
      )}
    </AdminCard>
  );
}
