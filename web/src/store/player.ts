import { create } from 'zustand'

/** Lo que se conserva de un vídeo al siguiente, en cualquier reproductor. */
interface PlayerState {
  volume: number
  isMuted: boolean
  isFullscreen: boolean

  setVolume: (v: number) => void
  toggleMute: () => void
  setFullscreen: (v: boolean) => void
}

export const usePlayerStore = create<PlayerState>()((set) => ({
  volume: 1,
  isMuted: false,
  isFullscreen: false,

  setVolume(v: number) {
    set({ volume: Math.max(0, Math.min(1, v)) })
  },

  toggleMute() {
    set((state) => ({ isMuted: !state.isMuted }))
  },

  setFullscreen(v: boolean) {
    set({ isFullscreen: v })
  },
}))
