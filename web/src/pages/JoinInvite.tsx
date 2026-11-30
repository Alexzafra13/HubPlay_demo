// JoinInvite — public /join page. An invite link is meant to be
// PASTED into the friend's own HubPlay, but people tap links. When
// they do, they land here (on the inviter's server) and we explain
// the one step left, with a copy button. The #fragment carrying the
// code never reaches the server, so nothing sensitive is logged.

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Copy } from "lucide-react";

import { Button } from "@/components/common";
import { BrandWordmark } from "@/components/layout/BrandWordmark";
import { copyText } from "@/pages/admin/federation/inviteUi";

export default function JoinInvite() {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const link = typeof window !== "undefined" ? window.location.href : "";
  const valid = link.includes("#hp1.");

  return (
    <main className="flex min-h-dvh flex-col items-center justify-center gap-8 bg-bg-base px-4 py-10">
      <BrandWordmark />
      <section className="w-full max-w-md rounded-[--radius-lg] border border-border bg-bg-card p-6">
        <h1 className="text-xl font-semibold text-text-primary">
          {t("join.title", { defaultValue: "Te han invitado a conectar vuestros HubPlay" })}
        </h1>
        {valid ? (
          <>
            <p className="mt-2 text-sm text-text-secondary">
              {t("join.intro", {
                defaultValue: "Solo te queda un paso, y se hace desde TU HubPlay:",
              })}
            </p>
            <ol className="mt-4 flex flex-col gap-2 text-sm text-text-primary">
              <li>1. {t("join.step1", { defaultValue: "Copia este enlace." })}</li>
              <li>
                2.{" "}
                {t("join.step2", {
                  defaultValue: "Abre tu HubPlay → Administración → Servidores amigos.",
                })}
              </li>
              <li>
                3.{" "}
                {t("join.step3", {
                  defaultValue: "Pégalo en «Tengo una invitación» y pulsa Conectar.",
                })}
              </li>
            </ol>
            <Button
              className="mt-5 w-full"
              onClick={async () => {
                if (await copyText(link)) {
                  setCopied(true);
                  window.setTimeout(() => setCopied(false), 2000);
                }
              }}
            >
              {copied ? <Check className="size-4" aria-hidden="true" /> : <Copy className="size-4" aria-hidden="true" />}
              {copied
                ? t("join.copied", { defaultValue: "¡Copiado!" })
                : t("join.copy", { defaultValue: "Copiar enlace" })}
            </Button>
            <p className="mt-4 text-xs text-text-muted">
              {t("join.noServer", {
                defaultValue:
                  "¿No tienes HubPlay? Pídele a quien te invitó que te cree un usuario en su servidor.",
              })}
            </p>
          </>
        ) : (
          <p className="mt-2 text-sm text-text-secondary">
            {t("join.invalid", {
              defaultValue:
                "Este enlace está incompleto. Pide a tu amigo que te lo vuelva a enviar.",
            })}
          </p>
        )}
      </section>
    </main>
  );
}
