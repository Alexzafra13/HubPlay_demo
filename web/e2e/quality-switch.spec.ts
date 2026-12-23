// Elegir una calidad en un vídeo que iba directo: el servidor lo convierte de
// verdad (antes todas las variantes eran la misma copia) y sigue en el punto.
import { test, expect, type Page } from "@playwright/test";
import { HubplayServer, binaryPath } from "./helpers/server";
import { loginViaUI, openPlayer, waitForPlayback, videoTime } from "./helpers/player";

const videoHeight = (page: Page) =>
  page.evaluate(() => document.querySelector("video")?.videoHeight ?? 0);

async function pickQuality(page: Page, name: string) {
  await page.mouse.move(640, 360);
  await page.getByRole("button", { name: "Ajustes", exact: true }).click();
  await page.getByRole("button", { name, exact: true }).click();
}

test.describe("smoke: calidad", () => {
  let server: HubplayServer;
  let episodeId = "";

  test.beforeAll(async () => {
    server = new HubplayServer(binaryPath());
    await server.start();
    await server.provision({ movies: 1, episodes: 2 });
    episodeId = await server.findItemId(server.showLibraryId, "Pilot", "episode");
  });

  test.afterAll(async () => {
    await server?.stop();
  });

  test("bajar a 360p y volver a automática", async ({ page }) => {
    await loginViaUI(page, server);
    await openPlayer(page, server, episodeId);
    await waitForPlayback(page, 4);
    expect(await videoHeight(page)).toBe(480);
    const before = await videoTime(page);

    await pickQuality(page, "360p");
    await expect.poll(() => videoHeight(page), { timeout: 30_000 }).toBe(360);
    await waitForPlayback(page, before - 2);
    expect(await videoTime(page)).toBeLessThan(before + 15);

    await pickQuality(page, "Auto");
    await expect.poll(() => videoHeight(page), { timeout: 30_000 }).toBe(480);
    await waitForPlayback(page, before - 2);
  });
});
