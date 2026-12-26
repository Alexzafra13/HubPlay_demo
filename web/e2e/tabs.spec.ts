// El servidor admite cinco conexiones de avisos en vivo por usuario. Con dos
// por pestaña, la tercera se quedaba sin avisos y reintentaba sin parar.
import { test, expect } from "@playwright/test";
import { HubplayServer, binaryPath } from "./helpers/server";
import { loginViaUI } from "./helpers/player";

test.describe("smoke: varias pestañas", () => {
  let server: HubplayServer;

  test.beforeAll(async () => {
    server = new HubplayServer(binaryPath());
    await server.start();
    await server.provision({ movies: 1, episodes: 2 });
  });

  test.afterAll(async () => {
    await server?.stop();
  });

  test("cuatro pestañas reciben avisos en vivo", async ({ page, context }) => {
    const answers: number[] = [];
    context.on("response", (r) => {
      if (r.url().endsWith("/events")) answers.push(r.status());
    });
    await loginViaUI(page, server);
    for (let n = 2; n <= 4; n++) {
      const tab = await context.newPage();
      await tab.goto(server.baseURL);
      await expect(tab.getByText("Test Movie").first()).toBeVisible();
    }
    await expect.poll(() => answers.length).toBeGreaterThanOrEqual(4);
    expect(answers).toEqual([200, 200, 200, 200]);
  });
});
