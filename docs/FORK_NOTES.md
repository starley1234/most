# Заметки о форке (состав снапшота)

Дата снапшота: **2026-08-20**. Ветка: `arena/01a01ebb-most`.

## Происхождение

| Каталог | Upstream | Коммит | Описание коммита |
|---|---|---|---|
| `server/` | https://github.com/mattermost/mattermost-server | `bcc9ce5e` | docs(P14): reconcile developer docs drift through Mattermost Blocks (#38043) |
| `desktop/` | https://github.com/mattermost/desktop | `c220b81` | Bump anthropics/claude-code-action … (#3949) |
| `mobile/` | https://github.com/mattermost/mattermost-mobile | `88a2337` | [MM-68986][MM-69203] Add module to collect Session Attributes from Mobile App (#9830) |

Это **snapshot-форк** (срез исходников без upstream-истории git). История
upstream не переносилась намеренно: репозитории Mattermost насчитывают сотни
мегабайт git-объектов. Оригинальные коммиты можно всегда получить из upstream.

## Что вырезано из снапшота и почему

Ограничение среды: ~128 МБ / ~10 000 файлов. Вырезано всё, что не нужно для
чтения, сборки и адаптации кода:

### server/
| Вырезано | Размер | Причина / как вернуть |
|---|---|---|
| `docs/` | 209 МБ | Документация сайта docs.mattermost.com — доступна онлайн. Для внутреннего портала: `git clone --depth 1` upstream и забрать `docs/`. |
| `webapp/` | 116 МБ, ~8 800 файлов | Web-клиент (React). **Продуктово важен** — вернуть при первом же релизе: `git clone --depth 1 https://github.com/mattermost/mattermost-server tmp && cp -a tmp/webapp server/` (коммит `bcc9ce5e`). Перевод веб-клиента: `webapp/channels/src/i18n/ru.json`. |
| `e2e-tests/` | 48 МБ | Cypress/Playwright e2e-тесты. Вернуть так же, как `webapp/`. |
| `server/tests/*` файлы >500 КБ | ~27 МБ | Бинарные фикстуры интеграционных тестов (гигантские JPEG/GIF, zip-архивы). Сами `*_test.go` сохранены. |
| `server/i18n/*` кроме `en, ru, be, uk` | ~7 МБ | ~35 нецелевых локалей. Вернуть: `git checkout bcc9ce5e -- server/i18n/` из upstream-клона. |
| `tools/`, `.github/`, `.cursor/`, `.gitpod.yml` | ~2 МБ | CI-конфиги и линтеры Mattermost (тянут их Docker-образы). |
| `api/` → сохранён | — | OpenAPI-спеки v4/v6 сохранены в `server/api/`. |

### mobile/
| Вырезано | Причина |
|---|---|
| `detox/` (391 файл, 5.4 МБ) | Detox e2e-тесты. |
| `docs/`, `.github/`, `.circleci` | Доки и CI. |
| `assets/base/release/` (13 МБ) | Исходники splash-экранов; сгенерированные копии уже лежат в `android/app/src/main/res/` и `ios/Mattermost/Images.xcassets/`. |
| `android/.../drawable{,-night}-{h,x,xx}hdpi/splash_background.png` (~15 МБ) | Оставлены только `xxxhdpi` (светлая+тёмная) — Android автоматически масштабирует в меньшие плотности. Полный набор — из upstream. |

### desktop/
Вырезан только `.git`. Полный снапшот (813 файлов).

## Итоговый состав

* `server/` — 3 300 файлов, ~51 МБ (Go-сервер + OpenAPI + i18n en/ru/be/uk + шаблоны писем)
* `desktop/` — 813 файлов, ~12 МБ
* `mobile/` — 3 581 файл, ~52 МБ

## Ветки/теги upstream на момент снапшота

* mattermost-server: master (ветка разработки v10.x+, `bcc9ce5e`)
* desktop: master (`c220b81`)
* mattermost-mobile: master (`88a2337`) — классическое React Native-приложение
  (новый клиент на базе «mattermost/client» monorepo в снапшот не входит)

## Как обновляться с upstream

```bash
# пример для сервера
git clone --depth 1 https://github.com/mattermost/mattermost-server /tmp/mm
export MM_REF=$(git -C /tmp/mm rev-parse --short HEAD)
rsync -a --delete /tmp/mm/server/ ./server/          # + api, docs по необходимости
# повторить выборочные удаления из таблиц выше (или не делать их, если лимит не критичен)
git checkout -b update/server-$MM_REF && git add -A && git commit -m "chore: sync server to $MM_REF"
```

Конфликты наших правок (см. `docs/RU-ADAPTATION.md`, раздел 8 «Контрольный список
патчей») локализованы в 4 файлах — переносится вручную за минуты.
