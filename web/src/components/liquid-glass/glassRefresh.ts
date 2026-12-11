// El cristal no repinta solo cuando cambia lo de detrás (imagen que carga,
// fundido del hero); `live` lo haría cada frame y deja el hilo principal al
// 100 %. En su lugar, al cargar una imagen o acabar una transición se lanza
// un `scroll` sintético, que la librería ya escucha para volver a pintar.
let installed = false;
let timer = 0;

export function installGlassRefresh() {
  if (installed || typeof window === "undefined") return;
  installed = true;
  const poke = () => {
    window.clearTimeout(timer);
    timer = window.setTimeout(() => window.dispatchEvent(new Event("scroll")), 60);
  };
  // `load` no burbujea: hace falta capture.
  document.addEventListener("load", poke, true);
  document.addEventListener("transitionend", poke, true);
}

// Cancela el repintado pendiente. Los tests la llaman al acabar: si no, el
// temporizador salta con el entorno ya cerrado y falla la ejecución.
export function cancelGlassRefresh() {
  clearTimeout(timer);
}
