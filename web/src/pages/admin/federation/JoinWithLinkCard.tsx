// "Tengo una invitación" — paste the link a friend sent. The server
// contacts theirs and checks it holds the key the link was made for;
// only then do we show "¿Conectar con …?". After connecting, the
// admin picks what to share right away (one less trip to the table).

import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { CheckCircle2, ShieldCheck } from "lucide-react";

import { useAcceptInviteLink, useInspectInviteLink } from "@/api/hooks/federation";
import type { FederationPeer } from "@/api/types";
import { AdminCard } from "@/components/admin/AdminCard";
import { Button, Spinner, UserAvatar } from "@/components/common";
import { SharesPanel } from "./SharesPanel";
import { inviteErrorMessage, looksLikeInviteLink } from "./inviteUi";

export function JoinWithLinkCard() {
  const { t } = useTranslation();
  const [link, setLink] = useState("");
  const inspect = useInspectInviteLink();
  const accept = useAcceptInviteLink();
  const [connected, setConnected] = useState<FederationPeer | null>(null);
  const lastInspected = useRef("");

  // Verify as soon as something link-shaped is pasted — no extra
  // "comprobar" button to find. Debounced from the change handler.
  const timer = useRef<number | null>(null);
  useEffect(
    () => () => {
      if (timer.current !== null) window.clearTimeout(timer.current);
    },
    [],
  );
  const onLinkChange = (raw: string) => {
    setLink(raw);
    if (timer.current !== null) window.clearTimeout(timer.current);
    const value = raw.trim();
    if (!looksLikeInviteLink(value) || value === lastInspected.current) return;
    timer.current = window.setTimeout(() => {
      lastInspected.current = value;
      accept.reset();
      inspect.mutate(value);
    }, 300);
  };

  const reset = () => {
    setLink("");
    setConnected(null);
    lastInspected.current = "";
    inspect.reset();
    accept.reset();
  };

  const info = inspect.data;
  const typed = link.trim().length > 0;
  const notALink = typed && !looksLikeInviteLink(link.trim());

  if (connected) {
    return (
      <AdminCard
        title={t("admin.federation.join.connectedTitle", {
          defaultValue: "Conectado con {{name}}",
          name: connected.name,
        })}
        description={t("admin.federation.join.connectedHint", {
          defaultValue:
            "Ya veis vuestros servidores. Elige qué bibliotecas tuyas puede ver {{name}}; lo puedes cambiar cuando quieras.",
          name: connected.name,
        })}
        footerActions={
          <Button size="sm" onClick={reset}>
            {t("admin.federation.join.done", { defaultValue: "Hecho" })}
          </Button>
        }
      >
        <SharesPanel peer={connected} />
      </AdminCard>
    );
  }

  return (
    <AdminCard
      title={t("admin.federation.join.cardTitle", { defaultValue: "Tengo una invitación" })}
      description={t("admin.federation.join.cardHint", {
        defaultValue: "Pega aquí el enlace que te ha enviado tu amigo.",
      })}
      footerHint={
        <span className="inline-flex items-center gap-1.5">
          <ShieldCheck className="size-3.5 shrink-0" aria-hidden="true" />
          {t("admin.federation.join.safety", {
            defaultValue: "HubPlay comprueba automáticamente que el servidor es quien dice ser.",
          })}
        </span>
      }
      footerActions={
        info ? (
          <>
            <Button size="sm" variant="ghost" onClick={reset} disabled={accept.isPending}>
              {t("common.cancel", { defaultValue: "Cancelar" })}
            </Button>
            <Button
              size="sm"
              isLoading={accept.isPending}
              onClick={() =>
                accept.mutate(link.trim(), { onSuccess: (peer) => setConnected(peer) })
              }
            >
              {t("admin.federation.join.connect", {
                defaultValue: "Conectar con {{name}}",
                name: info.name,
              })}
            </Button>
          </>
        ) : null
      }
    >
      <textarea
        value={link}
        onChange={(e) => onLinkChange(e.target.value)}
        rows={2}
        spellCheck={false}
        placeholder="https://…/join#hp1…"
        aria-label={t("admin.federation.join.inputLabel", { defaultValue: "Pega aquí el enlace de invitación" })}
        className="w-full resize-none rounded-(--radius-md) border border-border bg-bg-base px-3 py-2 font-mono text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent/30"
      />

      <div className="mt-3 min-h-[1.5rem]" aria-live="polite">
        {inspect.isPending && (
          <p className="flex items-center gap-2 text-sm text-text-muted">
            <Spinner size="sm" />
            {t("admin.federation.join.checking", {
              defaultValue: "Comprobando la invitación…",
            })}
          </p>
        )}
        {notALink && !inspect.isPending && (
          <p className="text-xs text-text-muted">
            {t("admin.federation.join.notALink", {
              defaultValue: "Pega el enlace completo; empieza por http y contiene /join#.",
            })}
          </p>
        )}
        {(inspect.isError || accept.isError) && (
          <p role="alert" className="text-sm text-error">
            {inviteErrorMessage(accept.error ?? inspect.error, t)}
          </p>
        )}
        {info && !accept.isError && (
          <div className="flex items-center gap-3 rounded-(--radius-md) border border-success/30 bg-success/5 p-3">
            <UserAvatar
              user={{
                username: info.name,
                display_name: info.name,
                avatar_color: info.avatar_color ?? undefined,
                avatar_image_url: info.avatar_image_url ?? null,
              }}
              size="md"
            />
            <div className="min-w-0">
              <p className="truncate text-sm font-semibold text-text-primary">{info.name}</p>
              <p className="flex items-center gap-1 text-xs text-success">
                <CheckCircle2 className="size-3.5" aria-hidden="true" />
                {t("admin.federation.join.verified", { defaultValue: "Identidad verificada" })}
              </p>
            </div>
          </div>
        )}
      </div>
    </AdminCard>
  );
}
