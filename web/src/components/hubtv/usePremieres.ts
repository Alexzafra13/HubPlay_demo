import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "@/api/client";
import type { HubTVPremiere } from "@/api/types";
import { useUserPreference } from "@/api/hooks";
import { TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import { shouldSkipTrailer } from "@/utils/trailers";

const NONE: HubTVPremiere[] = [];

/** Los estrenos para las pausas de un canal, con tráiler en el idioma de
 *  la app; ninguno si el usuario no quiere tráileres. */
export function usePremieres(channelId: string): HubTVPremiere[] {
  const { i18n } = useTranslation();
  const [enabled] = useUserPreference<boolean>(TRAILERS_ENABLED_PREF_KEY, true);
  const lang = i18n.language.slice(0, 2);
  const { data } = useQuery({
    queryKey: ["hubtv", "premieres", channelId, lang],
    queryFn: async () => (await api.getHubTVPremieres(channelId, lang)).filter((p) => p.trailer.site === "YouTube"),
    enabled: !shouldSkipTrailer(!enabled),
    staleTime: 3_600_000,
    retry: false,
  });
  return data ?? NONE;
}
