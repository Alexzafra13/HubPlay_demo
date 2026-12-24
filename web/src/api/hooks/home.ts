// Lo que pide Inicio.

import { useQuery } from "@tanstack/react-query";
import type { UseQueryOptions } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type {
  HomeLayout,
  HomeLiveNowChannel,
  HomeHeroItem,
  HomeRecommendedItem,
  HomeTrendingItem,
} from "../types";

export function useHomeLayout(
  options?: Partial<UseQueryOptions<HomeLayout>>,
) {
  return useQuery<HomeLayout>({
    queryKey: queryKeys.homeLayout,
    queryFn: () => api.getHomeLayout(),
    // The layout document is small and rarely changes — keep it
    // fresh longer than catalog data, since a user toggling a rail
    // expects an immediate refetch via the mutation invalidation
    // anyway.
    staleTime: 5 * 60 * 1000,
    ...options,
  });
}

/** La portada de Inicio; el servidor la cambia cada día. */
export function useHomeHero() {
  return useQuery<HomeHeroItem[]>({
    queryKey: queryKeys.homeHero,
    queryFn: () => api.getHomeHero(),
    staleTime: 5 * 60 * 1000,
  });
}

export function useHomeTrending(
  options?: Partial<UseQueryOptions<HomeTrendingItem[]>>,
) {
  return useQuery<HomeTrendingItem[]>({
    queryKey: queryKeys.homeTrending,
    queryFn: () => api.getHomeTrending(),
    // Trending is a server-wide aggregate over a 7-day window.
    // It moves slowly — five-minute stale window keeps the rail
    // stable across navigations without hammering the DB.
    staleTime: 5 * 60 * 1000,
    ...options,
  });
}

export function useHomeRecommended(
  options?: Partial<UseQueryOptions<HomeRecommendedItem[]>>,
) {
  return useQuery<HomeRecommendedItem[]>({
    queryKey: queryKeys.homeRecommended,
    queryFn: () => api.getHomeRecommended(20),
    // Recommendations are derived from the user's genre affinity,
    // which only shifts when they finish (or significantly start)
    // something new. A five-minute stale window matches Trending,
    // and the home page refetches anyway when the layout changes.
    staleTime: 5 * 60 * 1000,
    ...options,
  });
}

export function useHomeLiveNow(
  options?: Partial<UseQueryOptions<HomeLiveNowChannel[]>>,
) {
  return useQuery<HomeLiveNowChannel[]>({
    queryKey: queryKeys.homeLiveNow,
    queryFn: () => api.getHomeLiveNow(12),
    // EPG slots flip every ~30 min in the worst case (most are
    // longer). 60s is generous; the user's manual navigation back
    // to Home will always pick up the latest anyway.
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    ...options,
  });
}
