import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import i18n from "@/i18n";
import type { Library } from "@/api/types";

const update = vi.fn();
const preflight = vi.fn();
const refresh = vi.fn();
vi.mock("@/api/hooks", () => ({
  useUpdateLibrary: () => ({ mutate: update, isPending: false, error: null }),
  useRefreshM3U: () => ({ mutate: refresh }),
  usePrefetchBrowseLibraryDirectories: () => () => Promise.resolve(),
  usePreflightM3U: () => ({ mutate: preflight, isPending: false, error: null, data: undefined }),
}));

import { LibraryEditModal } from "./LibraryEditModal";

const xtream = {
  id: "lib-12345678",
  name: "Mi tele",
  content_type: "livetv",
  source_type: "xtream",
  base_url: "http://tv:8080",
  username: "pepe",
  xtream_format: "api",
  language_filter: [],
  tls_insecure: false,
} as unknown as Library;

beforeAll(() => i18n.changeLanguage("es"));

describe("LibraryEditModal con una cuenta Xtream", () => {
  beforeEach(() => vi.clearAllMocks());

  it("guarda sin pedir la contraseña y no la borra", () => {
    render(<LibraryEditModal target={xtream} onClose={() => {}} />);
    expect(screen.getByRole("tab", { name: "Xtream Codes" })).toHaveAttribute("aria-selected", "true");
    fireEvent.change(screen.getByLabelText("Usuario"), { target: { value: "juan" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    const { data } = update.mock.calls[0][0];
    expect(data).toMatchObject({ source_type: "xtream", base_url: "http://tv:8080", username: "juan" });
    expect(data.password).toBeUndefined();
  });

  it("las películas y series se pueden quitar, y quitadas siguen al volver a abrir", () => {
    const { unmount } = render(<LibraryEditModal target={xtream} onClose={() => {}} />);
    fireEvent.click(screen.getByRole("checkbox", { name: /Películas y series/ }));
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(update.mock.calls[0][0].data.xtream_vod).toBe(false);
    unmount();
    render(<LibraryEditModal target={{ ...xtream, xtream_vod: false }} onClose={() => {}} />);
    expect(screen.getByRole("checkbox", { name: /Películas y series/ })).not.toBeChecked();
  });

  it("prueba la conexión con la contraseña guardada", () => {
    render(<LibraryEditModal target={xtream} onClose={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Probar conexión" }));
    expect(preflight.mock.calls[0][0]).toMatchObject({ library_id: xtream.id, username: "pepe" });
  });
});

describe("LibraryEditModal con una lista M3U", () => {
  beforeEach(() => vi.clearAllMocks());
  const m3u = {
    ...xtream,
    source_type: "m3u",
    m3u_url: "http://x/l.m3u",
    base_url: undefined,
    username: undefined,
  } as unknown as Library;
  const save = () => fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
  const finish = () => act(() => void update.mock.calls[0][1].onSuccess());

  it("cambiar solo el nombre no vuelve a bajar la lista", () => {
    render(<LibraryEditModal target={m3u} onClose={() => {}} />);
    fireEvent.change(screen.getByDisplayValue("Mi tele"), { target: { value: "Otra" } });
    save();
    finish();
    expect(refresh).not.toHaveBeenCalled();
  });

  it("cambiar el User-Agent la vuelve a bajar", () => {
    render(<LibraryEditModal target={m3u} onClose={() => {}} />);
    fireEvent.change(screen.getByLabelText("User-Agent (opcional)"), { target: { value: "App/1" } });
    save();
    finish();
    expect(refresh).toHaveBeenCalledWith(m3u.id);
  });

  it("pasa de URL a archivo y rechaza lo que no es una lista", async () => {
    render(<LibraryEditModal target={m3u} onClose={() => {}} />);
    fireEvent.click(screen.getByLabelText("Subir archivo"));
    expect(screen.getByRole("tab", { name: "M3U" })).toHaveAttribute("aria-selected", "true");
    const input = screen.getByLabelText("Archivo M3U");
    fireEvent.change(input, { target: { files: [new File(["hola"], "foto.txt")] } });
    expect(await screen.findByRole("alert")).toHaveTextContent("no es una lista M3U");
    save();
    expect(update).not.toHaveBeenCalled();

    const file = new File(["#EXTM3U\n#EXTINF:-1,Uno\nhttp://x/1"], "lista.m3u");
    fireEvent.change(input, { target: { files: [file] } });
    expect(await screen.findByText("lista.m3u")).toBeInTheDocument();
    save();
    expect(update.mock.calls[0][0]).toMatchObject({ data: { source_type: "m3u_file" }, playlist: file });
    finish();
    expect(refresh).toHaveBeenCalledWith(m3u.id);
  });
});

describe("LibraryEditModal con varias carpetas", () => {
  beforeEach(() => vi.clearAllMocks());
  const movies = {
    id: "lib-pelis",
    name: "Pelis",
    content_type: "movies",
    paths: ["/disco1/pelis", "/disco2/pelis"],
  } as unknown as Library;

  it("cambiar el nombre no pierde ninguna", () => {
    render(<LibraryEditModal target={movies} onClose={() => {}} />);
    fireEvent.change(screen.getByDisplayValue("Pelis"), { target: { value: "Cine" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(update.mock.calls[0][0].data).toEqual({ name: "Cine", paths: movies.paths });
  });

  it("se añaden y se quitan", () => {
    render(<LibraryEditModal target={movies} onClose={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Quitar /disco1/pelis" }));
    fireEvent.click(screen.getByRole("button", { name: "Añadir carpeta" }));
    fireEvent.change(screen.getByLabelText("Ruta 2"), { target: { value: "/disco3" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(update.mock.calls[0][0].data.paths).toEqual(["/disco2/pelis", "/disco3"]);
  });
});
