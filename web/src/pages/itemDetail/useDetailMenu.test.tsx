import { describe, it, expect, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import type { ItemDetail } from "@/api/types";
import { useItemActions } from "@/store/itemActions";
import { useDetailMenu } from "./useDetailMenu";

function menu(type: string, over: Partial<Parameters<typeof useDetailMenu>[0]> = {}) {
  const args = {
    item: { id: "x", type } as unknown as ItemDetail,
    itemId: "x",
    canEditImages: false,
    canEditMetadata: false,
    onOpenImageManager: vi.fn(),
    ...over,
  };
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
  );
  return renderHook(() => useDetailMenu(args), { wrapper }).result.current;
}

describe("useDetailMenu", () => {
  it("quien edita metadatos ve la información del archivo; una serie no tiene", () => {
    const info = (type: string, canEditMetadata = true) =>
      menu(type, { canEditMetadata }).find((i) => /información del archivo|file info/i.test(i.label));
    info("movie")!.onClick();
    expect(useItemActions.getState()).toMatchObject({ action: "file-info", itemID: "x" });
    expect(info("series")).toBeUndefined();
    expect(info("movie", false)).toBeUndefined();
  });

  it("con los metadatos bloqueados dice por qué no se actualizan", () => {
    const refresh = (metadataLocked: boolean) =>
      menu("movie", { canEditMetadata: true, metadataLocked }).find((i) => /actualizar metadatos|refresh metadata/i.test(i.label))!;
    expect(refresh(true)).toMatchObject({ disabled: true, hint: expect.stringMatching(/bloqueados|locked/i) });
    expect(refresh(false).hint).toBeUndefined();
  });
});
