// Título que la barra de arriba muestra en la ficha cuando el título
// del hero ya ha pasado por debajo de ella (como el título grande de
// iOS que se recoge en la barra). null: la barra va sin título.
import { create } from "zustand";

interface BarTitleState {
  title: string | null;
  setTitle: (title: string | null) => void;
}

export const useBarTitle = create<BarTitleState>()((set) => ({
  title: null,
  setTitle: (title) => set({ title }),
}));
