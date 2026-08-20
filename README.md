# Форк Mattermost для крупной российской компании

Кorporативный мессенджер **«Мост»** — форк Mattermost (сервер + десктоп + мобильные
клиенты), адаптируемый для автономного развёртывания в контуре крупной российской
организации: доменная аутентификация (AD/LDAP), русская локализация, отсутствие
зависимостей от внешних (зарубежных) сервисов.

## Состав репозитория

| Каталог | Что это | Версия (upstream commit) | Лицензия |
|---|---|---|---|
| `server/` | Mattermost Server (Go): API v4, WebSocket, jobs, веб-клиент не входит — см. `docs/FORK_NOTES.md` | `bcc9ce5e` (2026-08-20) | AGPL v3 / Apache 2.0 для конфигов; `enterprise/` — Source Available |
| `desktop/` | Mattermost Desktop (Electron + React) | `c220b81` (2026-08-17) | Apache 2.0 |
| `mobile/` | Mattermost Mobile (React Native: Android/iOS) | `88a2337` (2026-08-18) | Apache 2.0 |
| `docs/` | Документация форка | — | — |

## С чего начать

1. **`docs/HOW-IT-WORKS.md`** — как всё устроено простыми словами + команды для
   локальной настройки Windows (`c:\github\most`): вернуть webapp, собрать,
   проверить.
2. **`docs/RU-ADAPTATION.md`** — анализ кода и полный план модификаций для
   российской компании: LDAP, русификация, независимость от внешних сервисов.
3. **`docs/FORK_NOTES.md`** — что именно вошло в снапшот, что вырезано и как
   восстановить вырезанное (web-клиент, локали, e2e-тесты).

## Ключевые факты о форке (кратко)

* **LDAP**: в open-source части сервера есть только интерфейс
  (`server/einterfaces/ldap.go`); реализация поставляется в приватном модуле
  `github.com/mattermost/enterprise/ldap` и включается build-тегом `enterprise`.
  Для независимости реализуется собственный модуль (см.
  `docs/RU-ADAPTATION.md`, раздел 2).
* **Русификация**: русский перевод уже есть и достаточно полон
  (`server/i18n/ru.json` — сервер/письма, в webapp и mobile — свои `ru.json`).
  Нужно переключить дефолты (сделано в этом форке: дефолтная локаль `ru`) и
  перевести брендинг/шаблоны писем.
* **Исходящие соединения к mattermost.com** в версии сообщества:
  security-update-check, маркетплейс плагинов, push-шлюз MHPNS, ссылки
  SupportSettings, Sentry. В форке дефолты переключены на «всё выключено /
  внутренний контур» (см. раздел 3), push и маркетплейс настраиваются на
  собственную инфраструктуру.

## Изменения, внесённые форком

**Этап 1 — дефолты независимости** (commit `feat(ru-adaptation)`):

1. `server/public/model/config.go` — дефолтная локаль `ru` (сервер и клиент),
   `LogSettings.EnableDiagnostics = false` (отключает и Sentry по умолчанию),
   `ServiceSettings.EnableSecurityFixAlert = false`, NPS-плагин опросов не
   включается автоматически.
2. `server/channels/app/security_update_check.go` — URL проверки security-бюллетеней
   можно переопределять переменной окружения `MM_SECURITY_UPDATE_CHECK_URL`.
3. `desktop/src/common/config/buildConfig.ts` — автообновление через
   `releases.mattermost.com` выключено по умолчанию; обновления раздаёт ИТ-отдел.

**Этап 2 — LDAP без лицензии** (commit `feat(ldap)`):

4. `server/channels/ldap/` — собственный драйвер LDAP/AD на открытой
   библиотеке `go-ldap` (MIT): вход по AD, JIT-создание пользователей,
   периодическая синхронизация (worker+scheduler), группы, фото из каталога,
   диагностика соединения. Подключается в community-сборке автоматически
   (`server/enterprise/rufork_ldap.go`).
5. Сняты все лицензионные проверки LDAP в `api4/ldap.go` и `channels/app/`.
6. `server/config-example-ru.json` — эталонный конфиг изолированного контура
   (AD/LDAPS, PostgreSQL, MinIO, SMTP, телеметрия/маркетплейс off).
7. Desktop/mobile: внешние ссылки заменены на внутренний портал
   (`most.corp.local` — поменяйте на свой).
8. Скрипты: `scripts/restore-webapp.ps1` (вернуть web-клиент),
   `scripts/audit-external-calls.ps1` (аудит внешних вызовов),
   `scripts/check-translation-coverage.ps1` (полнота перевода) — у всех есть
   bash-варианты для CI.

## Сборка (справочно)

```bash
# Сервер (Go >= 1.24, см. server/go.mod)
cd server && make build   # либо: go build -o bin/mattermost ./cmd/mattermost

# Desktop (Node.js, npm)
cd desktop && npm ci && npm run build

# Mobile (Node.js + JDK/Xcode)
cd mobile && npm ci && # см. mobile/README.md
```

> Web-клиент (`webapp/`) не включён в снапшот из-за ограничений на размер —
> подключается одной командой из upstream, см. `docs/FORK_NOTES.md`.

## Лицензии и trademarks

* Сервер: исходники под **AGPL v3** (с исключениями), `server/templates`,
  `server/i18n`, `server/public` — **Apache 2.0**; `server/enterprise/` —
  Mattermost Source Available License (коммерческая для production).
* Desktop, Mobile: **Apache 2.0**.
* «Mattermost» — товарный знак Mattermost, Inc. При внутреннем использовании —
  ок; при внешнем распространении продукта — сменить название/брендинг
  (см. `docs/RU-ADAPTATION.md`, раздел 6).
