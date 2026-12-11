import { create } from "zustand";
import type { Channel, EPGProgram } from "@/api/types";

// Programa que enseña la ficha de arriba de la guía. Va aparte de la
// rejilla: al pasar el ratón solo se repinta la ficha, no las filas.
export interface GuideFocusTarget {
  channel: Channel;
  program: EPGProgram | null;
}

interface GuideFocusState {
  /** Bajo el ratón o con el foco del teclado. */
  hovered: GuideFocusTarget | null;
  /** Elegido con clic; la ficha vuelve a él al salir de la rejilla. */
  pinned: GuideFocusTarget | null;
  hover: (t: GuideFocusTarget | null) => void;
  pin: (t: GuideFocusTarget | null) => void;
}

export const useGuideFocus = create<GuideFocusState>()((set) => ({
  hovered: null,
  pinned: null,
  hover: (hovered) =>
    set((s) =>
      s.hovered?.channel.id === hovered?.channel.id &&
      s.hovered?.program?.start_time === hovered?.program?.start_time
        ? s
        : { hovered },
    ),
  pin: (pinned) => set({ pinned }),
}));
