import { HubTVLogo } from "./HubTVLogo";

/** La cortinilla del canal entre programas, como en la tele: el logo
 *  de HubPlay TV que entra despacio sobre el color del canal. Tapa
 *  además los segundos en los que el servidor prepara lo siguiente. */
export function Ident({ channel, upcoming }: { channel: { name: string; number: number; color: string }; upcoming?: string }) {
  return (
    <div
      role="status"
      aria-label={channel.name}
      className="absolute inset-0 flex flex-col items-center justify-center gap-5 bg-black"
      style={{ background: `radial-gradient(circle at 50% 45%, ${channel.color || "#0dbfff"}40 0%, #000 65%)` }}
    >
      <div className="animate-[hubtv-ident_1.2s_cubic-bezier(0.2,0.8,0.2,1)_both] motion-reduce:animate-none">
        <HubTVLogo height={72} className="drop-shadow-[0_6px_30px_rgba(0,0,0,0.6)] md:h-24" />
      </div>
      <p className="animate-[fade-in_0.6s_ease-out_0.5s_both] text-sm font-semibold tracking-wide text-white/80">
        <span className="tabular-nums text-white/50">{channel.number}</span> · {channel.name}
      </p>
      {upcoming && (
        <p className="animate-[fade-in_0.6s_ease-out_0.8s_both] max-w-[80vw] truncate text-base text-white/70">{upcoming}</p>
      )}
    </div>
  );
}
