import { describe, it, expect, vi, beforeEach } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import "@/i18n";
import type { Library } from "@/api/types";

const me = vi.hoisted(() => ({ data: {} as Record<string, boolean> }));
const scan = vi.hoisted(() => vi.fn());
const refresh = vi.hoisted(() => vi.fn());
const setDisabled = vi.hoisted(() => vi.fn());
vi.mock("@/api/hooks", () => {
  const idle = () => ({ mutate: vi.fn(), isPending: false });
  return {
    useMe: () => me,
    useScanLibrary: () => ({ mutate: scan, isPending: false }),
    useRefreshLibraryImages: idle,
    useRefreshM3U: () => ({ mutate: refresh, isPending: false }),
    useRefreshEPG: idle,
    useSetLibraryDisabled: () => ({ mutate: setDisabled, isPending: false }),
  };
});

import { LibraryCard } from "./LibraryCard";

const movies = { id: "l1", name: "Pelis", content_type: "movies", paths: ["/m"], item_count: 3 } as unknown as Library;
const tv = { id: "l2", name: "Tele", content_type: "livetv", paths: [], item_count: 3 } as unknown as Library;

function show(library: Library, onShowMessage = vi.fn()) {
  render(
    <MemoryRouter>
      <ul>
        <LibraryCard
          library={library}
          scanning={false}
          onEdit={vi.fn()}
          onDelete={vi.fn()}
          onShowMessage={onShowMessage}
        />
      </ul>
    </MemoryRouter>,
  );
  return onShowMessage;
}
const openMenu = () => fireEvent.click(screen.getByRole("button", { expanded: false }));

beforeEach(() => vi.clearAllMocks());

describe("LibraryCard", () => {
  it("actualizar metadatos dice si ha arrancado", () => {
    me.data = { can_manage_libraries: true };
    const onShowMessage = show(movies);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /refresh metadata/i }));
    expect(scan.mock.calls[0][0]).toEqual({ id: "l1", refreshMetadata: true });
    scan.mock.calls[0][1].onError();
    expect(onShowMessage).toHaveBeenCalledWith(expect.objectContaining({ type: "error" }));
  });

  it("al importar una lista dice cuántos canales se ha saltado", () => {
    me.data = { can_manage_iptv: true };
    const onShowMessage = show(tv);
    fireEvent.click(screen.getByRole("button", { name: /channels/i }));
    const { onSuccess } = refresh.mock.calls[0][1];
    onSuccess({ channels_imported: 12, unplayable: 3 });
    expect(onShowMessage.mock.lastCall?.[0].text).toMatch(/12 channels imported\. 3 channels can't be played/);
    onSuccess({ channels_imported: 12, unplayable: 0 });
    expect(onShowMessage.mock.lastCall?.[0].text).toBe("12 channels imported");
  });

  it("una lista de TV se desactiva desde el menú y se activa con un botón", () => {
    me.data = { can_manage_libraries: true, can_manage_iptv: true };
    show(tv);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: /turn off/i }));
    expect(setDisabled.mock.calls[0][0]).toEqual({ id: "l2", disabled: true });
    cleanup();
    show({ ...tv, disabled: true });
    expect(screen.getByText("Off")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
    expect(setDisabled.mock.calls[1][0]).toEqual({ id: "l2", disabled: false });
  });

  it("con permiso solo para la TV en vivo no se ofrece escanear, editar ni borrar", () => {
    me.data = { can_manage_iptv: true };
    show(movies);
    expect(screen.queryByRole("button", { name: /scan/i })).toBeNull();
    show(tv);
    openMenu();
    expect(screen.queryByRole("menuitem", { name: /edit|delete/i })).toBeNull();
  });
});
