// Cristal líquido con los valores de HubPlay. Va como primer hijo de un
// elemento con `data-glass-host`.
//
// El cristal no repinta solo cuando cambia lo de detrás (imagen que carga,
// fundido del hero); `live` lo haría cada frame y deja el hilo principal al
// 100 %. En su lugar, al cargar una imagen o acabar una transición se lanza
// un `scroll` sintético, que la librería ya escucha para volver a pintar.
import { GlassLayer, type GlassLayerProps } from "./glass-layer";

let installed = false;
let timer = 0;

function installRefresh() {
  if (installed || typeof window === "undefined") return;
  installed = true;
  // Se guarda `window`: en los tests el temporizador puede saltar después de
  // que el entorno lo haya quitado del ámbito global.
  const w = window;
  const poke = () => {
    w.clearTimeout(timer);
    timer = w.setTimeout(() => w.dispatchEvent(new Event("scroll")), 60);
  };
  // `load` no burbujea: hace falta capture.
  document.addEventListener("load", poke, true);
  document.addEventListener("transitionend", poke, true);
}

export function HubGlass(props: GlassLayerProps) {
  installRefresh();
  return <GlassLayer pull={false} {...props} />;
}
