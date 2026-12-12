import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { AddonSource } from "../types";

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
