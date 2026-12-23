// Smoke (d) del audit 2026-06-10: zapear 3 canales de Live TV sin
// spinner colgado. Cubre import M3U → transmux (ffmpeg MPEG-TS → HLS
// en vivo) → useLiveHls en el player fullscreen, y el zap desde
// "Canales similares".
//
// El upstream es un servidor HTTP del propio test sirviendo un MPEG-TS
// sintético en loopback. El guard SSRF del transmux (y del proxy) lo
// bloquearía por defecto; el harness arranca el server con
// `iptv.allow_private_upstreams: true` (ver helpers/server.ts) para
// permitir upstreams de LAN/loopback en este smoke.
import http from "node:http";
import { readFile } from "node:fs/promises";
import { test, expect, type Page } from "@playwright/test";
import { LIVE_TS_DURATION, LIVE_TS_FILE } from "./helpers/media";
import { HubplayServer, binaryPath } from "./helpers/server";
import { loginViaUI } from "./helpers/player";

const CHANNELS = ["Canal Uno", "Canal Dos", "Canal Tres"];
// Nombre larguísimo en otro grupo (no entra en "Canales similares"): en el
// móvil no debe ensanchar la lista más que la pantalla.
const LONG_NAME = "Canal con un nombre larguísimo que no cabe en la pantalla de un móvil de ninguna manera";

/** Emite `data` como un directo: una ráfaga inicial (para que el
 *  transmux arranque rápido, como el buffer de un panel IPTV) y luego a
 *  ~1,5x tiempo real hasta que el cliente cuelga. Un canal real nunca
 *  llega a EOF; servir el fichero de golpe sí, y con el ffmpeg 8 de
 *  Ubuntu 26.04 (runner de CI) `-reconnect_at_eof` no lo vuelve a pedir:
 *  ffmpeg se comía los 180 s en ~200 ms y salía con código 0 antes del
 *  primer segmento (502 TRANSMUX_FAILED y canal sin reproducir). */
function streamLive(data: Buffer, res: http.ServerResponse): void {
  const bytesPerSec = data.length / LIVE_TS_DURATION;
  const tickMs = 100;
  const chunk = Math.ceil((bytesPerSec * 1.5 * tickMs) / 1000);
  let off = Math.min(data.length, Math.ceil(bytesPerSec * 4)); // ~4 s de ráfaga
  res.write(data.subarray(0, off));
  const timer = setInterval(() => {
    if (off >= data.length) {
      clearInterval(timer);
      res.end();
      return;
    }
    res.write(data.subarray(off, off + chunk));
    off += chunk;
  }, tickMs);
  res.on("close", () => clearInterval(timer));
}

/** Upstream IPTV sintético: /playlist.m3u + /stream/N.ts en loopback. */
async function startUpstream(): Promise<{ url: string; close: () => void }> {
  const live = await readFile(LIVE_TS_FILE);
  const server = http.createServer((req, res) => {
    if (req.url === "/playlist.m3u") {
      const base = `http://${req.headers.host}`;
      const lines = ["#EXTM3U"];
      CHANNELS.forEach((name, i) => {
        // Mismo group-title para que los tres caigan en la misma
        // categoría → aparecen juntos en "Canales similares" (el zap).
        lines.push(`#EXTINF:-1 tvg-id="e2e${i + 1}" group-title="Noticias",${name}`);
        lines.push(`${base}/stream/${i + 1}.ts`);
      });
      lines.push(`#EXTINF:-1 tvg-id="e2elong" group-title="Otros",${LONG_NAME}`);
      lines.push(`${base}/stream/9.ts`);
      res.writeHead(200, { "Content-Type": "application/x-mpegurl" });
      res.end(lines.join("\n") + "\n");
      return;
    }
    if (req.url?.endsWith(".ts")) {
      res.writeHead(200, { "Content-Type": "video/mp2t" });
      streamLive(live, res);
      return;
    }
    res.writeHead(404).end();
  });
  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      const port = typeof addr === "object" && addr ? addr.port : 0;
      resolve({
        url: `http://127.0.0.1:${port}`,
        close: () => server.close(),
      });
    });
  });
}

/** El <video> del canal (ChannelPlayer lo etiqueta con el nombre)
 *  reproduce de verdad — la definición de "sin spinner colgado". */
/** Peticiones a /api/ y errores de consola del test en curso (ver test). */
const netLog: string[] = [];

async function waitChannelPlaying(page: Page, name: string): Promise<void> {
  try {
    await page.waitForFunction(
      (n) => {
        const v = document.querySelector(`video[aria-label="${n}"]`);
        return v instanceof HTMLVideoElement && v.readyState >= 2 && v.currentTime > 0.5;
      },
      name,
      { timeout: 30_000 },
    );
  } catch (err) {
    // Estado del <video> al vencer el plazo: distingue "nunca cargó"
    // (readyState 0, networkState) de "cargó pero no avanza" o de un
    // MediaError del decoder. Sin esto el fallo solo dice "timeout".
    const state = await page.evaluate((n) => {
      const v = document.querySelector(`video[aria-label="${n}"]`);
      if (!(v instanceof HTMLVideoElement)) return { found: false };
      const ranges: string[] = [];
      for (let i = 0; i < v.buffered.length; i++) {
        ranges.push(`${v.buffered.start(i).toFixed(1)}-${v.buffered.end(i).toFixed(1)}`);
      }
      return {
        found: true,
        readyState: v.readyState,
        networkState: v.networkState,
        currentTime: v.currentTime,
        paused: v.paused,
        buffered: ranges.join(","),
        error: v.error ? `${v.error.code} ${v.error.message}` : null,
      };
    }, name);
    const trail = netLog.filter((l) => !l.includes("/events")).slice(-40).join("\n  ");
    throw new Error(`canal "${name}" sin reproducir: ${JSON.stringify(state)}\n  ${trail}`, { cause: err });
  }
}

test.describe("smoke: zapping Live TV", () => {
  let server: HubplayServer;
  let upstream: { url: string; close: () => void };

  test.beforeAll(async () => {
    upstream = await startUpstream();
    server = new HubplayServer(binaryPath());
    await server.start();
    await server.provision({ movies: 1, episodes: 2 });
    await server.provisionLiveTV(`${upstream.url}/playlist.m3u`, CHANNELS.length + 1);
  });

  test.afterAll(async () => {
    await server?.stop();
    upstream?.close();
  });

  test("zapear 3 canales sin spinner colgado", async ({ page }) => {
    // Rastro de red de la API para el diagnóstico de waitChannelPlaying:
    // distingue "el player nunca pidió el manifest" de "el server no
    // contestó" o "contestó con error".
    netLog.length = 0;
    const t0 = Date.now();
    const stamp = () => `${((Date.now() - t0) / 1000).toFixed(1)}s`;
    const short = (u: string) => u.replace(/^https?:\/\/[^/]+/, "");
    page.on("request", (r) => {
      if (r.url().includes("/api/")) netLog.push(`${stamp()} → ${r.method()} ${short(r.url())}`);
    });
    page.on("response", (r) => {
      if (r.url().includes("/api/")) netLog.push(`${stamp()} ← ${r.status()} ${short(r.url())}`);
    });
    page.on("requestfailed", (r) => {
      if (r.url().includes("/api/")) netLog.push(`${stamp()} ✗ ${r.failure()?.errorText} ${short(r.url())}`);
    });
    page.on("console", (m) => {
      if (m.type() === "error" || m.type() === "warning") netLog.push(`${stamp()} console.${m.type()}: ${m.text().slice(0, 200)}`);
    });

    await loginViaUI(page, server);
    await page.goto(`${server.baseURL}/live-tv`);

    // La vista previa de la guía (PC) enseña un canal y su play abre el fullscreen.
    const playButton = page
      .getByRole("button", { name: /^Reproducir Canal (Uno|Dos|Tres)/ })
      .first();
    await expect(playButton).toBeVisible({ timeout: 20_000 });
    const playLabel = (await playButton.getAttribute("aria-label")) ?? "";
    const first = CHANNELS.find((c) => playLabel.endsWith(c)) ?? CHANNELS[0];
    await playButton.click();

    // Fullscreen: el primer canal reproduce (transmux cold-start).
    const overlay = page.getByRole("dialog", { name: /EN VIVO/ });
    await expect(overlay).toBeVisible({ timeout: 10_000 });
    await waitChannelPlaying(page, first);

    // Zap a los otros dos desde "Canales similares". Cada salto
    // arranca otra sesión de transmux — el spinner debe resolverse
    // en frío en segundos, no quedarse colgado (PB-27/28).
    const others = CHANNELS.filter((c) => c !== first);
    await overlay.getByRole("tab", { name: /Canales similares/ }).click();
    for (const name of others) {
      await overlay.getByRole("button", { name, exact: false }).click();
      await waitChannelPlaying(page, name);
    }
  });

  test("en el móvil la lista de canales no se sale de la pantalla", async ({ page }) => {
    // Si algo es más ancho que la pantalla, Safari reduce la página al
    // hacer scroll (pasó con la rejilla de tarjetas y un título largo).
    await page.setViewportSize({ width: 390, height: 844 });
    await loginViaUI(page, server);
    await page.goto(`${server.baseURL}/live-tv`);
    await expect(page.getByRole("button", { name: new RegExp(LONG_NAME) })).toBeVisible({ timeout: 20_000 });
    const { scroll, client } = await page.evaluate(() => ({
      scroll: document.documentElement.scrollWidth,
      client: document.documentElement.clientWidth,
    }));
    expect(scroll).toBeLessThanOrEqual(client);
  });

  test("en el móvil el botón de guardar el orden no queda tapado", async ({ page }) => {
    // La barra de pestañas lo tapaba. Pantalla baja: así va pegado abajo.
    await page.setViewportSize({ width: 390, height: 500 });
    await loginViaUI(page, server);
    await page.goto(`${server.baseURL}/live-tv/customize`);
    await page.getByRole("button", { name: /^Ocultar/ }).first().click();
    await page.evaluate(() => window.scrollTo(0, 0));
    const save = page.getByRole("button", { name: "Guardar", exact: true });
    await expect(save).toBeEnabled();
    const onTop = await save.evaluate((el) => {
      const r = el.getBoundingClientRect();
      return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
    });
    expect(onTop).toBe(true);
  });
});
