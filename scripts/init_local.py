import argparse
import os
from pathlib import Path
import secrets
import sys
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument("--data-root", type=Path)
parser.add_argument("--profile", choices=("local", "demo"), default="local")
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
target = root / ".env"
if target.exists():
    print("Using existing .env")
    raise SystemExit(0)
data = (args.data_root or root / ".runtime" / "data" / args.profile).resolve()
for name in ("db", "uploads", "config", "indexes", "indexes/models"):
    (data / name).mkdir(mode=0o700, parents=True, exist_ok=True)
demo = args.profile == "demo"
values = dict(APP_PROFILE=args.profile, SEED_DEMO=str(demo).lower(),
              DEMO_QUICK_SWITCH=str(demo).lower(), LLM_MODE="mock", DB_DRIVER="sqlite",
              DATA_ROOT=data, SQLITE_PATH=data / "db" / ("research_ai_demo.db" if demo else "research_ai.db"),
              DB_NAME="research_ai_demo.db" if demo else "research_ai.db",
              UPLOAD_DIR=data / "uploads", INDEX_DIR=data / "indexes", EMBEDDING_DIR=data / "indexes/models",
              HTTP_BIND="127.0.0.1", HTTP_PORT=8080, RAG_PORT=8001, RAG_BASE_URL="http://127.0.0.1:8001",
              APP_UID=os.getuid() if os.name == "posix" else 1000,
              APP_GID=os.getgid() if os.name == "posix" else 1000, JWT_SECRET=secrets.token_hex(32),
              RAG_SERVICE_TOKEN=secrets.token_hex(32))
if demo:
    for account in ("STUDENT_LIN", "MENTOR_ZHU", "ADMIN"):
        values["DEMO_PASSWORD_" + account] = secrets.token_urlsafe(24)
with tempfile.NamedTemporaryFile("w", dir=root, encoding="utf-8", newline="\n", delete=False) as tmp:
    tmp.writelines(f"{k}={v.as_posix() if isinstance(v, Path) else v}\n" for k, v in values.items())
try:
    if os.name == "nt":
        os.rename(tmp.name, target)  # Windows rename fails if the destination already exists.
    else:
        os.link(tmp.name, target)
except FileExistsError:
    pass
finally:
    Path(tmp.name).unlink(missing_ok=True)
sys.stdout.reconfigure(errors="backslashreplace")
print(f"Initialized {args.profile} at {data}")
