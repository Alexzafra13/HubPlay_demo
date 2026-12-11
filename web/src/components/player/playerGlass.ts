// Cristal de los controles del reproductor. Es CSS y no el WebGL de la
// librería: este copia el DOM y no ve los fotogramas del vídeo, mientras que
// `backdrop-filter` sí desenfoca lo que hay detrás y lo hace la GPU.
export const PLAYER_GLASS =
  "bg-white/[0.09] backdrop-blur-md backdrop-saturate-150 shadow-[inset_0_1px_0_rgb(255_255_255/0.22),inset_0_0_0_1px_rgb(255_255_255/0.10),0_8px_24px_rgb(0_0_0/0.30)]";

/** Botón redondo dentro de una cápsula de cristal. */
export const PLAYER_GLASS_BTN =
  "inline-flex size-9 sm:size-10 shrink-0 items-center justify-center rounded-full text-white/85 transition-colors hover:bg-white/15 hover:text-white cursor-pointer";

/** Superficie más opaca para lo que tiene texto (menús, hojas, avisos). */
export const PLAYER_GLASS_SURFACE =
  "bg-neutral-900/75 text-white shadow-2xl backdrop-blur-xl backdrop-saturate-150";

/** Menús de pistas y ajustes en escritorio. */
export const PLAYER_GLASS_MENU = `${PLAYER_GLASS_SURFACE} rounded-3xl p-1.5`;
