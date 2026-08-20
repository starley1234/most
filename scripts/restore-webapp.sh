#!/usr/bin/env bash
# restore-webapp.sh — вернуть web-клиент (webapp/) в снапшот форка «Мост».
# См. restore-webapp.ps1 (Windows) — здесь то же самое для Linux/macOS/CI.
set -euo pipefail

REF="${1:-bcc9ce5e}"
REPO_URL="${REPO_URL:-https://github.com/mattermost/mattermost-server.git}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEST="$ROOT/server/webapp"
TMP="$(mktemp -d)/mm-webapp"

echo "== «Мост»: восстановление webapp/ из $REPO_URL ($REF)"

if [ -d "$DEST" ]; then
    echo "!! $DEST уже существует — сначала удалите." >&2
    exit 1
fi

git clone --depth 1 --filter=blob:none --no-checkout "$REPO_URL" "$TMP"
if ! git -C "$TMP" fetch --depth 1 origin "$REF"; then
    echo "!! коммит $REF не удалось скачать, беру origin/master (проверьте совместимость!)"
    git -C "$TMP" fetch --depth 1 origin master
fi
git -C "$TMP" checkout FETCH_HEAD

cp -a "$TMP/webapp" "$DEST"
rm -rf "$(dirname "$TMP")"

echo "Готово: $(find "$DEST" -type f | wc -l) файлов в server/webapp"
echo "Перевод веб-клиента: server/webapp/channels/src/i18n/ru.json"
echo "Зафиксировать: git add server/webapp && git commit -m \"feat(webapp): import webapp @$REF\""
