import { useTranslation } from "react-i18next";
import type { HubTVSlot } from "@/api/types";
import { HubTVLogo } from "./HubTVLogo";

/** La cortinilla del canal entre programas, como en la tele: una línea de
 *  luz del color del canal se abre, el logo sale de ella y le cruza un
 *  brillo. Si lo que empieza es una cita ("Cine de noche"), la presenta.
 *  Tapa además los segundos en los que el servidor prepara lo siguiente.
 *  Solo mueve transform y opacity: no quita fluidez al vídeo que carga. */
export function Ident({ channel, slot }: { channel: { name: string; number: number; color: string }; slot?: HubTVSlot }) {
  const { t } = useTranslation();
  const color = channel.color || "#0dbfff";
  const title = slot && slot.kind !== "filler" ? [slot.title, slot.subtitle].filter(Boolean).join(" · ") : "";
  return (
    <div role="status" aria-label={channel.name} className="absolute inset-0 overflow-hidden bg-black" style={{ "--c": color } as React.CSSProperties}>
      {/* Dos luces del color del canal que se cruzan despacio. */}
      <div className="absolute -left-1/4 -top-1/2 h-[200%] w-full bg-[radial-gradient(closest-side,color-mix(in_srgb,var(--c)_38%,transparent),transparent)] motion-safe:animate-[hubtv-drift_7s_ease-out_both]" />
      <div className="absolute -bottom-1/2 -right-1/4 h-[200%] w-full bg-[radial-gradient(closest-side,color-mix(in_srgb,var(--c)_22%,transparent),transparent)] motion-safe:animate-[hubtv-drift_7s_ease-out_both_reverse]" />
      <div className="absolute inset-x-0 bottom-1/2 flex justify-center overflow-hidden pb-4 big:pb-7">
        <div className="relative motion-safe:animate-[hubtv-rise_0.9s_cubic-bezier(0.2,0.8,0.2,1)_0.35s_both]">
          <HubTVLogo className="h-10 big:h-20" />
          <div className="absolute inset-0 overflow-hidden [mask:url(/hubplaytv_logo.svg)_center/contain_no-repeat]" aria-hidden>
            <div className="h-full w-1/3 -translate-x-full bg-gradient-to-r from-transparent via-white to-transparent motion-safe:animate-[hubtv-shine_0.9s_ease-in-out_1.2s_both]" />
          </div>
        </div>
      </div>
      <div
        aria-hidden
        className="absolute inset-x-[12%] top-1/2 h-0.5 bg-[linear-gradient(90deg,transparent,var(--c)_20%,white_50%,var(--c)_80%,transparent)] motion-safe:animate-[hubtv-line_0.7s_cubic-bezier(0.2,0.8,0.2,1)_both] big:inset-x-[25%]"
      />
      <div className="absolute inset-x-0 top-1/2 flex flex-col items-center gap-2 px-6 pt-5 text-center big:gap-3 big:pt-8">
        {slot?.session ? (
          <p key="session" className="animate-[fade-in_0.6s_ease-out_both] text-3xl font-bold text-white big:text-6xl">{t(`hubtv.session.${slot.session}`)}</p>
        ) : (
          <p key="channel" className="animate-[fade-in_0.6s_ease-out_0.7s_both] text-sm font-semibold tracking-wide text-white/90 big:text-lg">{channel.name}</p>
        )}
        {title && <p className="max-w-full animate-[fade-in_0.6s_ease-out_0.3s_both] truncate text-base text-white/80 big:text-xl">{title}</p>}
      </div>
    </div>
  );
}
