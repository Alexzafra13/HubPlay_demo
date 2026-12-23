import type { Channel } from "@/api/types";
import type { DraftChannel } from "./ChannelOrderEditor";

/** Copia de trabajo de un canal para ordenarlo. Con varias listas a la vez
 *  (`listNames`) se ve de cuál es, y el buscador encuentra las de una. */
export function draftChannel(c: Channel, listNames?: Map<string, string>): DraftChannel {
  const list = listNames?.get(c.library_id);
  return {
    id: c.id,
    name: c.name,
    group_name: list ? [list, c.group_name].filter(Boolean).join(" · ") : c.group_name,
    hidden: !!c.hidden,
  };
}
