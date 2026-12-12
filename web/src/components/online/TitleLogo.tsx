import { useState } from "react";

// El logo tarda (pasa por el proxy) o puede no cargar: mientras tanto se ve el
// título en texto, para que la ficha nunca quede sin nombre.
export function TitleLogo({ logoUrl, title }: { logoUrl?: string; title: string }) {
  const [state, setState] = useState<"loading" | "ok" | "failed">("loading");
  const showLogo = logoUrl && state !== "failed";
  return (
    <>
      {showLogo && (
        <img
          src={logoUrl}
          alt={title}
          onLoad={() => setState("ok")}
          onError={() => setState("failed")}
          className={`max-h-28 max-w-[70vw] self-start object-contain ${state === "ok" ? "" : "hidden"}`}
        />
      )}
      {state !== "ok" && <h1 className="text-3xl font-bold text-white md:text-5xl">{title}</h1>}
    </>
  );
}
