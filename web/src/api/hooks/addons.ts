import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { AddonSource, SourceLanguages, TorrentSwitch } from "../types";

export function useSourceLanguages() {
  return useQuery<SourceLanguages>({
    queryKey: queryKeys.sourceLanguages,
    queryFn: () => api.getSourceLanguages(),
  });
}

export function useSetSourceLanguages() {
  const qc = useQueryClient();
  return useMutation<SourceLanguages, Error, string[]>({
    mutationFn: (langs) => api.setSourceLanguages(langs),
    onSuccess: (st) => {
      qc.setQueryData(queryKeys.sourceLanguages, st);
      // Lo que tiene fuente cambia con los idiomas.
      void qc.invalidateQueries({ queryKey: ["online"] });
      void qc.invalidateQueries({ queryKey: ["home"] });
    },
  });
}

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

export function useSetAddonTorrentUpload() {
  const qc = useQueryClient();
  return useMutation<TorrentSwitch, Error, NonNullable<TorrentSwitch["upload"]>>({
    mutationFn: (mode) => api.setAddonTorrentUpload(mode),
    onSuccess: (st) => qc.setQueryData(queryKeys.addonTorrents, st),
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
