// La PWA se queda abierta días (en el iPhone sigue en memoria) y el
// navegador solo busca una versión nueva al abrirla: tras actualizar el
// servidor seguía corriendo la web vieja. Al volver a la app se busca, y
// cuando la nueva toma el control se recarga una vez.
export function watchForUpdates(
  sw: ServiceWorkerContainer | undefined = navigator.serviceWorker,
  doc: Document = document,
  reload: () => void = () => window.location.reload(),
): void {
  if (!sw) return;
  // Sin controlador es la primera instalación: no hay web vieja que cambiar.
  const hadController = !!sw.controller;
  let reloaded = false;
  sw.addEventListener("controllerchange", () => {
    if (!hadController || reloaded) return;
    reloaded = true;
    reload();
  });
  doc.addEventListener("visibilitychange", () => {
    if (doc.visibilityState !== "visible") return;
    void sw
      .getRegistration()
      .then((r) => r?.update())
      .catch(() => {});
  });
}
