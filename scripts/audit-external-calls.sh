#!/usr/bin/env bash
# audit-external-calls.sh — поиск оставшихся внешних (интернет-) вызовов в коде.
# Linux/macOS/CI-вариант scripts/audit-external-calls.ps1.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DOMAINS=(
    "securityupdatecheck.mattermost.com"
    "push.mattermost.com"
    "hpns-de.mattermost.com"
    "global.push.mattermost.com"
    "us.push.mattermost.com"
    "push-test.mattermost.com"
    "api.integrations.mattermost.com"
    "marketplace.integrations.mattermost.com"
    "releases.mattermost.com"
    "docs.mattermost.com"
    "academy.mattermost.com"
    "forum.mattermost.com"
    "support.mattermost.com"
    "mattermost.com/pl"
    "sentry.io"
    "ingest.rudderstack.com"
)
EXCLUDES=(\.git node_modules go\.sum package-lock\.json CHANGELOG LICENSE NOTICE \
    docs/FORK_NOTES.md docs/RU-ADAPTATION.md scripts config-example-ru.json)

hits=0
for d in "${DOMAINS[@]}"; do
    while IFS= read -r file; do
        [ -z "$file" ] && continue
        echo "ВНЕШНИЙ ВЫЗОВ: ${file#$ROOT/}  [$d]"
        hits=$((hits + 1))
    done < <(grep -rilsF -- "$d" "$ROOT/server" "$ROOT/desktop" "$ROOT/mobile" 2>/dev/null \
        | grep -Ev "(${EXCLUDES[*]// /|})" || true)
done

if [ "$hits" -eq 0 ]; then
    echo "OK: внешних runtime-вызовов не найдено."
    exit 0
fi
echo ""
echo "Найдено файлов с внешними вызовами: $hits"
echo "Каждую находку: выключить дефолтом, вынести в конфиг или заменить внутренним адресом."
exit 1
