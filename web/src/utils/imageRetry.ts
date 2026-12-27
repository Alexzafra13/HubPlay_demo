import { api } from "@/api/client";

// Un <img> no pasa por el cliente de la API: con la sesión caducada (dura 15
// minutos) o un fallo de red se quedaba roto hasta recargar. La primera vez
// que falla una imagen nuestra se pide por el cliente, que renueva la sesión
// y reintenta, y se vuelve a cargar. Si tampoco, el fallo sigue su curso.
const LOCAL = "/api/v1/images/file/";
const retried = new WeakMap<HTMLImageElement, string>();

export function retryImage(event: Event) {
  const img = event.target;
  if (!(img instanceof HTMLImageElement)) return;
  const { src } = img;
  const base = location.origin + LOCAL;
  if (!src.startsWith(base) || retried.get(img) === src) return;
  retried.set(img, src);
  event.stopImmediatePropagation();
  img.style.visibility = "hidden"; // sin el icono de imagen rota mientras
  void api
    .loadImage(src.slice(base.length))
    .then(
      () => {
        if (img.src === src) img.src = src;
      },
      () => {
        if (img.src === src) img.dispatchEvent(new Event("error"));
      },
    )
    .finally(() => {
      img.style.visibility = "";
    });
}

export function watchImages() {
  // `error` no burbujea: hace falta capture.
  document.addEventListener("error", retryImage, true);
}
