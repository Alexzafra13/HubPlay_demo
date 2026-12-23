// Episodios de una serie online: cuál va después y cómo se nombran en
// "Seguir viendo".

interface Ep {
  id: string;
  season: number;
  episode: number;
  title?: string;
}

// En orden de emisión; los especiales (temporada 0) no cuentan para
// "seguir viendo".
function inOrder<T extends Ep>(eps: T[]): T[] {
  return eps.filter((e) => e.season > 0).sort((a, b) => a.season - b.season || a.episode - b.episode);
}

/** El episodio por el que empezar una serie. */
export function firstEpisode<T extends Ep>(eps: T[]): T | undefined {
  return inOrder(eps)[0] ?? eps[0];
}

/** El que va después de este (el siguiente de la temporada o el primero de la siguiente). */
export function nextEpisode<T extends Ep>(eps: T[], id: string): T | undefined {
  const all = inOrder(eps);
  const i = all.findIndex((e) => e.id === id);
  return i >= 0 ? all[i + 1] : undefined;
}

/** "T1 · E3 · Título". */
export function episodeLabel(e: Ep): string {
  return `T${e.season} · E${e.episode}${e.title ? ` · ${e.title}` : ""}`;
}

/** 1:02:30 o 42:05. */
export function clock(totalSeconds: number): string {
  const s = Math.max(0, Math.floor(totalSeconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}
