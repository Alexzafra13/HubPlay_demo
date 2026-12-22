import { describe, it, expect, vi, beforeAll, beforeEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import i18n from "@/i18n";
import type { Library } from "@/api/types";

const update = vi.fn();
const preflight = vi.fn();
vi.mock("@/api/hooks", () => ({
  useUpdateLibrary: () => ({ mutate: update, isPending: false, error: null }),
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

  it("prueba la conexión con la contraseña guardada", () => {
    render(<LibraryEditModal target={xtream} onClose={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Probar conexión" }));
    expect(preflight.mock.calls[0][0]).toMatchObject({ library_id: xtream.id, username: "pepe" });
  });
});
