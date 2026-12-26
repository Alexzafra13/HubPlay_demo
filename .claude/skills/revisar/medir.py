#!/usr/bin/env python3
"""Mide la API de HubPlay en un servidor aparte, con datos inventados.

Compila, crea una base de datos temporal, arranca en un puerto libre, mide y
lo borra todo. Nunca usa config/ ni el puerto 8096.

    python .claude/skills/revisar/medir.py [opciones] [/api/v1/ruta ...]

  --json FICHERO    guarda las medidas
  --antes FICHERO   compara con unas medidas guardadas
  --perfil CARPETA  deja ahí cpu.prof, heap.prof y el binario
  --segundos N      duración de la carga (10)
  --items N / --canales N   tamaño de la biblioteca (5000 / 20000)
  --base FICHERO    guarda ahí los datos la primera vez y los reutiliza
"""
import argparse
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

RAIZ = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
RUTAS = ["/api/v1/items?limit=50", "/api/v1/items/latest?limit=20",
         "/api/v1/items/search?q=Movie&limit=50", "/api/v1/items/genres", "/api/v1/libraries"]
TOKEN_METRICAS = "medir"
EXE = ".exe" if os.name == "nt" else ""


def pedir(url, token="", cuerpo=None):
    datos = json.dumps(cuerpo).encode() if cuerpo is not None else None
    r = urllib.request.Request(url, data=datos, headers={"Content-Type": "application/json"})
    if token:
        r.add_header("Authorization", "Bearer " + token)
    t = time.perf_counter()
    try:
        with urllib.request.urlopen(r, timeout=60) as resp:
            cont, estado = resp.read(), resp.status
    except urllib.error.HTTPError as e:
        cont, estado = e.read(), e.code
    return estado, cont, (time.perf_counter() - t) * 1000


def metrica(base, nombre):
    texto = pedir(base + "/metrics", TOKEN_METRICAS)[1].decode()
    m = re.search(rf"^{nombre} (\S+)", texto, re.M)
    return float(m.group(1)) if m else None


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("rutas", nargs="*")
    p.add_argument("--json")
    p.add_argument("--antes")
    p.add_argument("--perfil")
    p.add_argument("--segundos", type=int, default=10)
    p.add_argument("--items", type=int, default=5000)
    p.add_argument("--canales", type=int, default=20000)
    p.add_argument("--base")
    a = p.parse_args()
    sys.stdout.reconfigure(encoding="utf-8")

    tmp = tempfile.mkdtemp(prefix="hubplay-medir-").replace("\\", "/")
    proc = None
    try:
        for cmd in ("hubplay", "hpseed", "hploadgen"):
            subprocess.run(["go", "build", "-o", f"{tmp}/{cmd}{EXE}", f"./cmd/{cmd}"], cwd=RAIZ, check=True)
        if a.base and os.path.exists(a.base):
            shutil.copy(a.base, f"{tmp}/hubplay.db")
        else:
            subprocess.run([f"{tmp}/hpseed{EXE}", "-db", f"{tmp}/hubplay.db", "-items", str(a.items),
                            "-channels", str(a.canales)], cwd=tmp, check=True, stdout=subprocess.DEVNULL)
            if a.base:
                shutil.copy(f"{tmp}/hubplay.db", a.base)
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            puerto = s.getsockname()[1]
        with open(f"{tmp}/hubplay.yaml", "w", encoding="utf-8") as f:
            f.write(f"""server: {{bind: "127.0.0.1", port: {puerto}}}
database: {{driver: "sqlite", path: "{tmp}/hubplay.db"}}
logging: {{level: "warn"}}
streaming: {{cache_dir: "{tmp}/cache"}}
observability: {{metrics_enabled: true, metrics_token: "{TOKEN_METRICAS}", pprof_enabled: true}}
mdns: {{enabled: false}}
discovery: {{enabled: false}}
""")
        base = f"http://127.0.0.1:{puerto}"
        with open(f"{tmp}/server.log", "w") as log:
            t0 = time.perf_counter()
            proc = subprocess.Popen([f"{tmp}/hubplay{EXE}", "--config", f"{tmp}/hubplay.yaml"],
                                    cwd=tmp, stdout=log, stderr=log)
        for _ in range(200):
            try:
                pedir(base + "/api/v1/setup/status")
                break
            except OSError:
                if proc.poll() is not None:
                    break
                time.sleep(0.05)
        else:
            sys.exit("el servidor no arranca")
        if proc.poll() is not None:
            sys.exit(open(f"{tmp}/server.log", encoding="utf-8", errors="replace").read()[-3000:])
        med = {"arranque ms": (time.perf_counter() - t0) * 1000}

        raw = pedir(base + "/api/v1/auth/login", cuerpo={"username": "admin", "password": "hubplay123"})[1]
        token = json.loads(raw)["data"]["access_token"]
        malas = 0
        for ruta in a.rutas or RUTAS:
            pedir(base + ruta, token)  # calentar
            ms = []
            for _ in range(60):
                estado, cont, t = pedir(base + ruta, token)
                ms.append(t)
            if estado != 200:
                malas += 1
                print(f"MAL {ruta}: HTTP {estado} {cont[:200]!r}")
                continue
            ms.sort()
            med[f"{ruta} p50 ms"], med[f"{ruta} p95 ms"] = ms[29], ms[56]
            med[f"{ruta} KB"] = len(cont) / 1024

        perfil = {}
        hilo = threading.Thread(target=lambda: perfil.update(
            cpu=pedir(f"{base}/debug/pprof/profile?seconds={a.segundos}", TOKEN_METRICAS)))
        hilo.start()
        sal = subprocess.run([f"{tmp}/hploadgen{EXE}", "-url", base, "-duration", f"{a.segundos}s",
                              "-workers", "8"], capture_output=True, text=True, check=True).stdout
        hilo.join()
        m = re.search(r"rps=([\d.]+)", sal)
        if not m:
            sys.exit("hploadgen no da rps: " + sal)
        med["catálogo peticiones/s"] = float(m.group(1))
        time.sleep(1)
        med["RAM tras carga MB"] = (metrica(base, "process_resident_memory_bytes") or 0) / 2**20
        med["gorutinas tras carga"] = metrica(base, "go_goroutines") or 0

        if a.perfil:
            os.makedirs(a.perfil, exist_ok=True)
            with open(os.path.join(a.perfil, "cpu.prof"), "wb") as f:
                f.write(perfil["cpu"][1])
            with open(os.path.join(a.perfil, "heap.prof"), "wb") as f:
                f.write(pedir(base + "/debug/pprof/heap", TOKEN_METRICAS)[1])
            shutil.copy(f"{tmp}/hubplay{EXE}", a.perfil)

        antes = json.load(open(a.antes, encoding="utf-8")) if a.antes else {}
        for k, v in med.items():
            extra = f"   antes {antes[k]:.1f} ({(v / antes[k] - 1) * 100:+.0f} %)" if antes.get(k) else ""
            print(f"{k:58} {v:10.1f}{extra}")
        if a.json:
            with open(a.json, "w", encoding="utf-8") as f:
                json.dump(med, f, ensure_ascii=False, indent=1)
        sys.exit(1 if malas else 0)
    finally:
        if proc and proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=15)
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    main()
