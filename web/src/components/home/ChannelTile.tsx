// ChannelTile — la imagen 16:9 de un canal en Inicio. Si la guía trae foto
// de lo que se emite, la foto con el logo en la esquina; si no, el logo
// entero sobre un fondo de su color. Nunca se abre el canal para sacar una
// captura: gastaría una de las conexiones de la lista.

import { useState } from "react";
import { hasLogoFailed, markLogoFailed } from "@/components/livetv/logoFailureCache";
import { cachedLogoInfo, isDark, readLogoInfo, type LogoInfo } from "@/components/livetv/logoInfo";

interface ChannelTileProps {
  name: string;
  logoUrl?: string | null;
  /** Color del canal cuando no hay logo. */
  color: string;
  programImage?: string;
  /** 0-100; sin guía, null. */
  progress?: number | null;
}

export function ChannelTile({ name, logoUrl, color, programImage, progress }: ChannelTileProps) {
  const [info, setInfo] = useState(() => cachedLogoInfo(logoUrl));
  const [logoFailed, setLogoFailed] = useState(() => hasLogoFailed(logoUrl));
  // Se guarda la URL y no un sí/no: al cambiar de programa se prueba la nueva.
  const [badImage, setBadImage] = useState<string>();
  const photo = programImage && programImage !== badImage ? programImage : null;
  const logo = logoUrl && !logoFailed ? logoUrl : null;

  return (
    <div
      className="card-lift relative aspect-video overflow-hidden rounded-(--radius-md) bg-bg-elevated"
      style={photo ? undefined : { background: tileBackground(logo ? info : undefined, logo ? null : color) }}
    >
      {photo && (
        <>
          <img
            src={photo}
            alt=""
            loading="lazy"
            className="size-full object-cover"
            // Muchas guías ponen ahí el logo o un cartel: no llenan una 16:9.
            onLoad={(e) => {
              const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
              if (w < 200 || w / h < 1.25) setBadImage(photo);
            }}
            onError={() => setBadImage(photo)}
          />
          <div aria-hidden className="absolute inset-0 bg-gradient-to-tr from-black/70 via-black/10 to-transparent" />
        </>
      )}

      {logo ? (
        <img
          src={logo}
          alt=""
          loading="lazy"
          className={
            photo
              ? "absolute bottom-3.5 left-3 h-[20%] w-[34%] object-contain object-left-bottom drop-shadow-[0_1px_4px_rgba(0,0,0,0.7)]"
              : "absolute inset-0 m-auto h-[64%] w-[66%] object-contain"
          }
          onLoad={(e) => setInfo(readLogoInfo(logo, e.currentTarget))}
          onError={() => {
            markLogoFailed(logo);
            setLogoFailed(true);
          }}
        />
      ) : (
        !photo && (
          <span
            aria-hidden
            className="absolute inset-0 flex items-center justify-center px-6 text-center text-xl leading-tight font-bold text-balance text-white"
          >
            <span className="line-clamp-2">{name}</span>
          </span>
        )
      )}

      {progress != null && (
        <div className="absolute inset-x-0 bottom-0 h-1 bg-black/50">
          <div className="h-full bg-accent" style={{ width: `${progress}%` }} />
        </div>
      )}
    </div>
  );
}

function tileBackground(info: LogoInfo | undefined, color: string | null): string | undefined {
  // El logo trae su propio fondo liso: la tarjeta lo continúa y no se ve el recorte.
  if (info?.backdrop) return info.backdrop;
  // Un logo negro sobre fondo oscuro no se lee.
  if (info?.tint && isDark(info.tint)) return "linear-gradient(160deg, #eef1f5, #c9d0d9)";
  const tint = info?.tint ?? color;
  if (!tint) return undefined;
  return `radial-gradient(130% 130% at 50% 0%, ${tint}47, ${tint}14 75%), #0e1217`;
}
