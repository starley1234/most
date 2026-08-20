#!/usr/bin/env bash
# check-translation-coverage.sh — полнота русского перевода (en vs ru).
# Linux/macOS/CI-вариант scripts/check-translation-coverage.ps1. Нужен python3.
set -uo pipefail

MIN="${1:-90}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

python3 - "$MIN" "$ROOT" <<'PY'
import json, sys, os

min_pct = float(sys.argv[1])
root = sys.argv[2]
pairs = [
    ("server",  "server/i18n/en.json", "server/i18n/ru.json"),
    ("desktop", "desktop/i18n/en.json", "desktop/i18n/ru.json"),
    ("mobile",  "mobile/assets/base/i18n/en.json", "mobile/assets/base/i18n/ru.json"),
    ("webapp",  "server/webapp/channels/src/i18n/en.json", "server/webapp/channels/src/i18n/ru.json"),
]

def leaf_keys(node, prefix=""):
    out = set()
    if isinstance(node, dict):
        for k, v in node.items():
            out |= leaf_keys(v, f"{prefix}.{k}" if prefix else k)
    else:
        out.add(prefix)
    return out

failed = False
for name, en_path, ru_path in pairs:
    en_abs, ru_abs = os.path.join(root, en_path), os.path.join(root, ru_path)
    if not os.path.exists(en_abs):
        print(f"{name:<12} пропущен (нет {en_path})")
        continue
    with open(en_abs, encoding="utf-8") as f:
        en = leaf_keys(json.load(f))
    ru = set()
    if os.path.exists(ru_abs):
        with open(ru_abs, encoding="utf-8") as f:
            ru = leaf_keys(json.load(f))
    missing = sorted(en - ru)
    total, covered = len(en), len(en) - len(missing)
    pct = round(100.0 * covered / total, 1) if total else 100.0
    mark = "OK" if pct >= min_pct else "НИЖЕ ПОРОГА"
    if pct < min_pct:
        failed = True
    print(f"{name:<12} переведено {covered}/{total} ({pct}%) {mark}")
    for m in missing[:20]:
        print(f"    нет перевода: {m}")
    if len(missing) > 20:
        print(f"    … и ещё {len(missing) - 20} ключей")

sys.exit(1 if failed else 0)
PY
