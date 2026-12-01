"""Pass the generated UTF-8 .env to a child via the native Windows Unicode environment."""
import os
from pathlib import Path
import subprocess
import sys

root = Path(__file__).resolve().parents[1]
config = root / ".env"
env = {}
if config.is_file():
    for line in config.read_text(encoding="utf-8-sig").splitlines():
        key, sep, value = line.partition("=")
        if sep and key.strip() and not key.lstrip().startswith("#"):
            env[key.strip()] = value
env.update(os.environ)
env.setdefault("GOPATH", str(root / ".runtime/gopath"))
env.setdefault("BIND_ADDR", env.get("HTTP_BIND", "127.0.0.1"))
env.setdefault("PORT", env.get("HTTP_PORT", "8080"))
env.setdefault("UVICORN_PORT", env.get("RAG_PORT", "8001"))
raise SystemExit(subprocess.call(sys.argv[1:], cwd=root, env=env))
