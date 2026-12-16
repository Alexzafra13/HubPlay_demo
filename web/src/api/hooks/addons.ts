import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { AddonSource, TorrentSwitch } from "../types";

export function useAddonTorrents() {
  return useQuery<TorrentSwitch>({
    queryKey: queryKeys.addonTorrents,
    queryFn: () => api.getAddonTorrents(),
  });
}

export function useSetAddonTorrents() {
  const qc = useQueryClient();
  return useMutation<TorrentSwitch, Error, boolean>({
    mutationFn: (on) => api.setAddonTorrents(on),
    onSuccess: (st) => {
      qc.setQueryData(queryKeys.addonTorrents, st);
      // Cada fuente dice si el servidor ve sus torrents.
      void qc.invalidateQueries({ queryKey: queryKeys.addons });
    },
  });
}

export function useAddons() {
  return useQuery<AddonSource[]>({
    queryKey: queryKeys.addons,
    queryFn: () => api.listAddons(),
  });
}

export function useAddAddon() {
  const qc = useQueryClient();
  return useMutation<AddonSource, Error, string>({
    mutationFn: (url) => api.addAddon(url),
    onSuccess: (src) => {
      qc.setQueryData<AddonSource[]>(queryKeys.addons, (old) => [...(old ?? []), src]);
    },
  });
}

export function useDeleteAddon() {
  const qc = useQueryClient();
  return useMutation<void, Error, string>({
    mutationFn: (url) => api.deleteAddon(url),
    onSuccess: (_, url) => {
      qc.setQueryData<AddonSource[]>(queryKeys.addons, (old) =>
        (old ?? []).filter((s) => s.manifest_url !== url),
      );
    },
  });
}
