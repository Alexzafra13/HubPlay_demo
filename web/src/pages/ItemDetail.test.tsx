import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter, Routes, Route } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import type { ItemDetail as ItemDetailT, MediaItem, UserData } from "@/api/types";

// ─── Mocks ───────────────────────────────────────────────────────────────────
//
// VideoPlayer transitively imports hls.js; mocking it with a no-op
// keeps this test from spinning up a real video element. ImageManager
// pulls in the admin dialog tree (heavy + irrelevant here).
//
// We use `importActual` so the rest of the @/components/player barrel
// (PlayerControls, TimeDisplay, types) is still real — otherwise any
// future import via the same barrel returns `undefined` and the test
// crashes far from the cause.

vi.mock("@/components/player", async () => {
  const actual = await vi.importActual<typeof import("@/components/player")>(
    "@/components/player",
  );
  return {
    ...actual,
    VideoPlayer: ({
      title,
      nextUp,
      audioStreams,
      masterPlaylistUrl,
      initialTextSubtitleIndex,
      onClose,
      onEnded,
    }: {
      masterPlaylistUrl?: string | null;
      initialTextSubtitleIndex?: number;
      title?: string;
      nextUp?: { title: string };
      audioStreams?: unknown[];
      onClose: () => void;
      onEnded?: () => void;
    }) => (
      <div data-testid="video-player">
        <span>{title}</span>
        <span data-testid="player-next-up">{nextUp?.title ?? "none"}</span>
        <span data-testid="player-audio-count">{audioStreams?.length ?? 0}</span>
        <span data-testid="player-url">{masterPlaylistUrl}</span>
        <span data-testid="player-text-sub">{initialTextSubtitleIndex ?? "none"}</span>
        <button onClick={onClose}>close-player</button>
        <button onClick={() => onEnded?.()}>fire-ended</button>
      </div>
    ),
  };
});

vi.mock("@/components/ImageManager", () => ({
  ImageManager: () => null,
}));

const apiMock = vi.hoisted(() => ({
  getMe: vi.fn(),
  getItem: vi.fn(),
  getItemChildren: vi.fn(),
  toggleFavorite: vi.fn(),
  markPlayed: vi.fn(),
  getStreamInfo: vi.fn(),
}));

vi.mock("@/api/client", () => ({
  api: apiMock,
}));

const authStoreState = {
  user: { id: "u-1", username: "tester", role: "user" } as { id: string; username: string; role: string } | null,
};

vi.mock("@/store/auth", () => ({
  useAuthStore: <T,>(selector: (s: typeof authStoreState) => T) => selector(authStoreState),
}));

import ItemDetail from "./ItemDetail";

// ─── Fixtures ────────────────────────────────────────────────────────────────

function makeMediaItem(overrides: Partial<MediaItem> = {}): MediaItem {
  return {
    id: "ep-1",
    type: "episode",
    title: "Episode 1",
    original_title: null,
    year: 2020,
    sort_title: "episode 1",
    overview: null,
    tagline: null,
    genres: [],
    community_rating: null,
    content_rating: null,
    duration_ticks: null,
    premiere_date: null,
    poster_url: null,
    backdrop_url: null,
    logo_url: null,
    parent_id: "season-1",
    series_id: "series-1",
    season_number: 1,
    episode_number: 1,
    path: null,
    ...overrides,
  };
}

function makeUserData(overrides: Partial<UserData> = {}): UserData {
  return {
    progress: {
      position_ticks: 0,
      percentage: 0,
      audio_stream_index: null,
      subtitle_stream_index: null,
    },
    is_favorite: false,
    played: false,
    play_count: 0,
    last_played_at: null,
    ...overrides,
  };
}

function makeItemDetail(overrides: Partial<ItemDetailT> = {}): ItemDetailT {
  // No `user_data: null` key here — the field is now optional
  // (matches what the backend serializes: key omitted, never null).
  // Tests that need a populated user_data pass it via overrides.
  return {
    ...makeMediaItem(),
    duration_ticks: 18_000_000_000,
    media_streams: [],
    people: [],
    ...overrides,
  };
}

// ─── Render helper ───────────────────────────────────────────────────────────

function renderItemDetail(itemId: string) {
  // Each test gets a fresh client so cached results don't leak across.
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0, staleTime: 0 },
      mutations: { retry: false },
    },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/items/${itemId}`]}>
        <Routes>
          <Route path="/items/:id" element={<ItemDetail />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  apiMock.getMe.mockReset().mockResolvedValue({ id: "u-1", username: "user", role: "user" });
  apiMock.getItem.mockReset();
  apiMock.getItemChildren.mockReset();
  apiMock.toggleFavorite.mockReset();
  apiMock.markPlayed.mockReset();
  apiMock.getStreamInfo.mockReset();
  authStoreState.user = { id: "u-1", username: "tester", role: "user" };
});

// ─── Tests ───────────────────────────────────────────────────────────────────

describe("ItemDetail", () => {
  it("renders a spinner while the item loads", () => {
    apiMock.getItem.mockImplementation(() => new Promise(() => {})); // never resolves
    renderItemDetail("ep-1");
    // Spinner exposes role="status"; query by role rather than the
    // tailwind class so a future swap of the spinner implementation
    // doesn't break the test.
    expect(screen.getByRole("status")).toBeInTheDocument();
  });

  it("renders the not-found state when the item query errors", async () => {
    apiMock.getItem.mockRejectedValue(new Error("404"));
    renderItemDetail("ep-missing");
    expect(await screen.findByText(/not found|no encontrado/i)).toBeInTheDocument();
  });

  it("renders the item title in the hero on happy path", async () => {
    apiMock.getItem.mockResolvedValue(makeItemDetail({ id: "ep-1", title: "Pilot" }));
    apiMock.getItemChildren.mockResolvedValue([]);
    renderItemDetail("ep-1");
    // Episodes render as "S01E01 · Pilot" so the show context lands in the
    // accessible name; substring-match keeps the assertion focused on the
    // title without coupling to the SxxExx prefix layout.
    expect(await screen.findByRole("heading", { name: /Pilot/ })).toBeInTheDocument();
  });

  it("reflects user_data.is_favorite in the hero favorite button", async () => {
    apiMock.getItem.mockResolvedValue(
      makeItemDetail({ user_data: makeUserData({ is_favorite: true }) }),
    );
    apiMock.getItemChildren.mockResolvedValue([]);
    renderItemDetail("ep-1");
    // The hero button gets the localized aria-label from i18n keys
    // we added in the dedupe commit. Watching that key go through
    // also doubles as a regression check on the i18n wiring.
    expect(
      await screen.findByLabelText(/remove from favorites|quitar de favoritos/i),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(/^add to favorites|^anadir a favoritos/i)).toBeNull();
  });

  it("calls toggleFavorite when the user clicks the favorite button", async () => {
    apiMock.getItem.mockResolvedValue(
      makeItemDetail({ user_data: makeUserData({ is_favorite: false }) }),
    );
    apiMock.getItemChildren.mockResolvedValue([]);
    apiMock.toggleFavorite.mockResolvedValue(makeUserData({ is_favorite: true }));
    renderItemDetail("ep-1");

    const btn = await screen.findByLabelText(/add to favorites|anadir a favoritos/i);
    fireEvent.click(btn);

    await waitFor(() => expect(apiMock.toggleFavorite).toHaveBeenCalledWith("ep-1"));
  });

  it("non-admin: info del medio en la portada y sin menú de admin", async () => {
    apiMock.getItem.mockResolvedValue(
      makeItemDetail({
        media_streams: [{
          index: 0, type: "video", codec: "h264", language: null, title: null,
          channels: null, width: 1920, height: 1080, bitrate: null,
          is_default: true, is_forced: false, hdr_type: null,
        }],
      }),
    );
    apiMock.getItemChildren.mockResolvedValue([]);
    renderItemDetail("ep-1");

    // La info del medio va en la portada (antes era una entrada del
    // menú que bajaba al final de la página): sin opciones de admin no
    // queda nada en el menú y no se pinta.
    const media = await screen.findByLabelText(/media info|info del medio/i);
    expect(media).toHaveTextContent(/1080p/i);
    expect(media).toHaveTextContent(/h264/i);
    expect(screen.queryByLabelText(/more options|mas opciones/i)).toBeNull();
    expect(screen.queryByText(/refresh metadata|actualizar metadatos/i)).toBeNull();
  });

  it("con permiso de metadatos sale su menú, sin el de carátulas", async () => {
    apiMock.getMe.mockResolvedValue({ id: "u-admin", username: "admin", role: "admin", can_edit_metadata: true });
    apiMock.getItem.mockResolvedValue(makeItemDetail());
    apiMock.getItemChildren.mockResolvedValue([]);
    renderItemDetail("ep-1");

    const kebab = await screen.findByLabelText(/more options|mas opciones/i);
    fireEvent.click(kebab);
    expect(screen.getByText(/refresh metadata|actualizar metadatos/i)).toBeInTheDocument();
    expect(screen.queryByText(/manage images|gestionar imágenes/i)).toBeNull();
  });

  // Regresión: los props per-item del player (pistas de audio, next-up,
  // título) deben derivar del item EN REPRODUCCIÓN, no del de la
  // página. Reproducir un episodio desde la fila de la temporada
  // montaba el player con los datos de la temporada (sin
  // media_streams) → sin selector de audio y sin "siguiente episodio".
  it("playing an episode from the season page feeds the player the episode's data", async () => {
    const audioStream = (index: number, lang: string) => ({
      index,
      type: "audio" as const,
      codec: "aac",
      language: lang,
      title: null,
      channels: 2,
      width: null,
      height: null,
      bitrate: null,
      is_default: index === 1,
      is_forced: false,
      hdr_type: null,
    });
    const season = makeItemDetail({
      id: "season-1",
      type: "season",
      title: "Season 1",
      parent_id: "series-1",
      season_number: 1,
      episode_number: null,
      media_streams: [],
    });
    const ep1Detail = makeItemDetail({
      id: "ep-1",
      title: "Episode 1",
      media_streams: [audioStream(1, "spa"), audioStream(2, "eng")],
    });
    const epRow = (id: string, n: number, title: string) =>
      makeMediaItem({ id, title, episode_number: n });

    apiMock.getItem.mockImplementation(async (id: string) => {
      if (id === "season-1") return season;
      if (id === "ep-1") return ep1Detail;
      throw new Error(`unexpected getItem(${id})`);
    });
    apiMock.getItemChildren.mockImplementation(async (id: string) =>
      id === "season-1"
        ? [epRow("ep-1", 1, "Episode 1"), epRow("ep-2", 2, "Episode 2")]
        : [],
    );
    apiMock.getStreamInfo.mockResolvedValue({ method: "Transcode", profiles: [] });

    renderItemDetail("season-1");

    // La fila del episodio dispara reproducción inline (sin navegar).
    const row = await screen.findByText(/Episode 1/);
    fireEvent.click(row);

    const player = await screen.findByTestId("video-player");
    // Pistas del EPISODIO (la temporada no tiene media_streams).
    await waitFor(() =>
      expect(screen.getByTestId("player-audio-count")).toHaveTextContent("2"),
    );
    // Next-up apunta al hermano siguiente del episodio en reproducción.
    await waitFor(() =>
      expect(screen.getByTestId("player-next-up")).toHaveTextContent("Episode 2"),
    );
    expect(player).toHaveTextContent("Episode 1");
  });

  describe("selectores de audio y subtítulos de la portada", () => {
    const stream = (index: number, type: string, codec: string, language: string, is_default = false) => ({
      index, type, codec, language, title: null, channels: type === "audio" ? 6 : null,
      width: null, height: null, bitrate: null, is_default, is_forced: false, hdr_type: null,
    });
    const streams = [
      stream(0, "video", "h264", ""),
      stream(1, "audio", "ac3", "eng", true),
      stream(2, "audio", "ac3", "spa"),
      stream(3, "subtitle", "subrip", "spa"),
      stream(4, "subtitle", "hdmv_pgs_subtitle", "eng"),
    ];

    // Abre el selector (menú de cristal) y elige la opción n-ésima.
    async function pick(name: RegExp, nth: number) {
      fireEvent.click(await screen.findByRole("button", { name }));
      fireEvent.click(screen.getAllByRole("menuitemradio")[nth]);
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    }

    async function playWith(audio: number, subtitle: number) {
      apiMock.getItem.mockResolvedValue(
        makeItemDetail({ media_streams: streams } as Partial<ItemDetailT>),
      );
      apiMock.getItemChildren.mockResolvedValue([]);
      apiMock.getStreamInfo.mockResolvedValue({ method: "Transcode", profiles: [] });
      renderItemDetail("ep-1");
      await pick(/^audio:/i, audio);
      await pick(/^(subtítulos|subtitles):/i, subtitle);
      fireEvent.click(screen.getByRole("button", { name: /^(play|reproducir)$/i }));
      await screen.findByTestId("video-player");
    }

    it("arranca con el audio y el subtítulo de texto elegidos", async () => {
      // Segundo audio (índice 1) y el subrip (text:3).
      await playWith(1, 1);
      expect(screen.getByTestId("player-url")).toHaveTextContent("audio=1");
      expect(screen.getByTestId("player-url")).not.toHaveTextContent("subtitle=");
      expect(screen.getByTestId("player-text-sub")).toHaveTextContent("3");
    });

    it("un subtítulo de imagen se pide quemado al transcoder", async () => {
      // Primer audio y el PGS (burn:1).
      await playWith(0, 2);
      expect(screen.getByTestId("player-url")).toHaveTextContent("subtitle=1");
      expect(screen.getByTestId("player-text-sub")).toHaveTextContent("none");
    });
  });
});
