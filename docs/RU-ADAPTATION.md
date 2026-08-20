# Модификация Mattermost для крупной российской компании

**Анализ кода и план работ.** Снапшот от 2026-08-20: server `bcc9ce5e`,
desktop `c220b81`, mobile `88a2337`. Все пути в документе — от корня репозитория.

---

## 1. Резюме

| Задача | Статус в upstream | Что делаем в форке |
|---|---|---|
| Аутентификация через корпоративный AD/LDAP | Реализация закрыта (платный enterprise-модуль) | Пишем свой модуль через открытую точку `RegisterLdapInterface` (раздел 3) |
| Русификация | Перевод есть (~90%+), дефолт — английский | Дефолт локали `ru` **сделано**; доращиваем перевод, брендинг, письма (раздел 4) |
| Независимость от внешних сервисов | Ряд вызовов на `*.mattermost.com` | Отключаем/заменяем на внутренние endpoint'ы (раздел 5), часть **сделано** |
| Автономная сборка | Зависимости из npm/GitHub/Docker Hub | Прокси-зеркала (Nexus/Artifactory), GOPROXY, registry-mirror (раздел 6) |
| Лицензионная чистота | AGPL v3 (сервер), Source Available (enterprise) | Не используем `server/enterprise/`, публикуем свои изменения (раздел 9) |

Объём первоочередных работ: ~2–3 спринта на backend-команду из 3–5 человек
(LDAP-модуль + вычистка внешних вызовов + CI), перевод — силами волонтёров/бюро
техписа, инфраструктура — параллельно.

---

## 2. Архитектура: где что искать в коде

### 2.1 Сервер (`server/`) — Go ~2 200 файлов

```
server/
├── cmd/mattermost/          # входная точка (main)
├── cmd/mmctl/               # CLI-админка
├── channels/
│   ├── app/                 # бизнес-логика (App struct): login, ldap-wiring,
│   │                        #   push_notifications, security_update_check,
│   │                        #   product_notices, email/ (письма)…
│   ├── api4/                # REST API v4 (handlers по ресурсам)
│   ├── jobs/                # фоновые задания (синк LDAP, indexing, …)
│   ├── store/               # слой БД (sqlx; Postgres/MySQL)
│   └── web/                 # websockets, webhooks, static
├── platform/                # сервисы платформы (config, search, mail, cluster)
├── public/                  # public API для плагинов: model (config.go —
│                            #   ВСЕ дефолты конфигурации), shared/
├── einterfaces/             # интерфейсы enterprise-фич: ldap.go, saml.go,
│                            #   push_proxy.go, cluster.go …  ← ключ к независимости
├── enterprise/              # заглушки + build-tag «enterprise»: реализация
│                            #   подтягивается из приватного модуля
│                            #   github.com/mattermost/enterprise/* (НЕ в репо)
├── i18n/                    # переводы сервера (en/ru/be/uk оставлены)
├── templates/               # шаблоны email-писем (html/mjml)
├── api/                     # OpenAPI-спеки (v4/v6)
└── fonts/                   # шрифт Nunito для рендера (внутренний, не CDN)
```

Важно: **монолит** с Dependency Injection через интерфейсы `einterfaces.*`.
Community-сборка (`go build ./cmd/mattermost`) не содержит enterprise-кода;
билд с тегом `-tags enterprise` подмешивает приватные пакеты.

### 2.2 Desktop (`desktop/`) — Electron + React + TypeScript

```
desktop/
├── src/main/                # main-процесс: app/, updateNotifier.ts,
│                            #   CriticalErrorHandler.ts (Sentry), downloadsManager
├── src/renderer/            # UI (tabs серверов, настройки)
├── src/common/config/
│   ├── buildConfig.ts       # ← КОНФИГ СБОРКИ: defaultServers, helpLink,
│   │                        #   enableUpdateNotifications, updateNotificationURL
│   └── defaultPreferences.ts# дефолты юзера (тема, локаль, tray…)
├── electron-builder.ts      # пакеты: MSI/DMG/AppImage (+ публикация релизов)
├── i18n/                    # 30+ языков, ru.json — 60 КБ
└── resources/               # иконки/сплэши (заменить при ребрендинге)
```

### 2.3 Mobile (`mobile/`) — React Native

```
mobile/
├── app/                     # JS/TS-код: screens, components, actions, init/
│   └── init/                # launch.ts, push_notifications.ts
├── assets/base/
│   ├── config.json          # ← URL'ы по умолчанию, телеметрия (Rudder), Sentry
│   └── i18n/ru.json         # перевод моб. клиента (188 КБ)
├── android/, ios/           # нативные проекты (RuStore/AppGallery — раздел 7)
└── libraries/@mattermost/   # вендорённые RN-библиотеки (не из npm!)
```

### 2.4 Web-клиент (не в снапшоте — см. docs/FORK_NOTES.md)

`webapp/` из того же upstream-репо: React+Redux, свой i18n
(`webapp/channels/src/i18n/ru.json`), System Console. Без него браузерного
клиента нет — desktop/mobile работают по API. **Обязательно вернуть в сборку.**

---

## 3. Аутентификация: AD/LDAP

### 3.1 Как устроено в upstream

* Открытая часть содержит **только интерфейс** — `server/einterfaces/ldap.go`:
  `LdapInterface` (DoLogin, GetUser, GetAllLdapUsers, GetGroup, StartSynchronizeJob,
  MigrateIDAttribute, FirstLoginSync, UpdateProfilePictureIfNecessary…) и
  `LdapDiagnosticInterface`.
* Реализация — приватный модуль `github.com/mattermost/enterprise/ldap`
  (`server/enterprise/external_imports.go`, build-тег `enterprise`), лицензируется
  (Professional). Файлы `server/enterprise/ldap.go` и `LICENSE.enterprise`
  это подтверждают.
* Точка внедрения в community-сборке — **`server/channels/app/enterprise.go`**:
  ```go
  var ldapInterface func(*App) einterfaces.LdapInterface
  func RegisterLdapInterface(f func(*App) einterfaces.LdapInterface) { ldapInterface = f }
  ```
* Вызовы из бизнес-логики: `server/channels/app/app.go:84` (`func (a *App) Ldap()`),
  авторизация — `server/channels/app/login.go:123`
  (`if *a.Config().LdapSettings.Enable && a.Ldap() != nil { … }`).
* Вся настройка уже описана в community-конфиге: `model.LdapSettings` —
  `server/public/model/config.go:2667+` (LdapServer/Port, ConnectionSecurity
  «TLS/StartTLS», BaseDN, BindUsername/Password, UserFilter/GroupFilter/
  GuestFilter/AdminFilter, FirstName/LastName/Email/Username/Id/LoginId/
  Picture attributes, SyncIntervalMinutes, SkipCertificateVerification,
  PublicCertificateFile, QueryTimeout…).
* API синхронизации групп: `server/channels/api4/ldap.go`, job —
  `server/channels/jobs/ldap_sync.go` (в community есть, но без
  `LdapInterface` они no-op).

Итог: **каркас LDAP в community-версии есть полностью, не хватает только
драйвера** — его и пишем.

### 3.2 План: собственный LDAP-модуль (лицензионно чистый)

Новый пакет `server/channels/ldap/` (или отдельный репо-модуль):

1. Библиотека: `github.com/go-ldap/ldap/v3` (MIT) — добавить в `server/go.mod`
   через внутреннее зеркало.
2. Реализовать `einterfaces.LdapInterface` + `LdapDiagnosticInterface`:
   * подключение/пул соединений, StartTLS/TLS с внутренним CA
     (`SkipCertificateVerification=false`, корень добавляется в системные);
   * `DoLogin` — Bind как пользователь (search → bind → проверка UserFilter,
     включая `AdminFilter` для выдачи sysadmin-роли);
   * `GetUser/GetAllLdapUsers` — поиск по `BaseDN`+`UserFilter`, маппинг
     атрибутов на поля `model.User` (см. 3.3);
   * `GetGroup/GetAllGroupsPage` — группы (для LDAP Group Sync → команды/каналы);
   * `StartSynchronizeJob` — связка с существующим job `channels/jobs/ldap_sync.go`
     (инкрементальная синхронизация по `SyncIntervalMinutes`);
   * `FirstLoginSync` — JIT-создание пользователя при первом входе;
   * `UpdateProfilePictureIfNecessary` — фото из AD (`thumbnailPhoto`, jpegPhoto).
3. Регистрация при старте (без build-тега enterprise):
   ```go
   // server/channels/ldap/ldap.go
   func init() { app.RegisterLdapInterface(NewLdapInterface) }
   ```
   плюс импорт пакета в `cmd/mattermost` (или через существующий механизм
   `platform/service` DI). Гейт по лицензии отключаем в
   `channels/app/login.go:225` и api4-хендлерах (`GetLdap` и др. —
   проверяют `*a.Srv().License().Features.LDAP`; заменить на признак
   «сборка Мост» — константа в `public/model/build.go`).
4. Диагностика в System Console: `server/channels/api4/ldap.go` + webapp-формы
   уже умеют «Test connection» — реализуем `LdapDiagnosticInterface.RunTest*`.
5. Тесты: mock-LDAP сервер (`testcontainers` или `lommx/ldif`), покрытие
   сценариев AD/FreeIPA/ALD Pro (см. 3.3–3.4).
6. MFA поверх LDAP: `einterfaces/mfa.go` — при необходимости TOTP добавляется
   отдельным модулем (или через внутренний SSO, см. 3.5).

Оценка: 3–4 недели работы senior Go-разработчика + тестирование на реальном AD.

### 3.3 Маппинг атрибутов Microsoft Active Directory

| Настройка (`LdapSettings`) | Значение для MS AD | Примечание |
|---|---|---|
| `LdapServer` / `LdapPort` | `dc01.corp.local` / `636` | TLS обязателен |
| `ConnectionSecurity` | `TLS` | StartTLS — для 389 |
| `BaseDN` | `DC=corp,DC=local` | часто `OU=Employees,…` |
| `BindUsername` | `CN=svc-mattermost,OU=Service Accounts,…` | отдельная УЗ без интерактивного входа |
| `UserFilter` | `(&(objectCategory=Person)(sAMAccountName={0})(!(userAccountControl:1.2.840.113556.1.4.803:=2)))` | {0} подставит логин; вырезаем отключённых |
| `AdminFilter` | `(memberOf=CN=MM-Admins,OU=Groups,…)` | кто получит sysadmin |
| `IdAttribute` | `objectSid` | стабильный GUID (НЕ sAMAccountName — переименование ломает связь) |
| `UsernameAttribute` | `sAMAccountName` | |
| `EmailAttribute` | `mail` | |
| `FirstNameAttribute` / `LastNameAttribute` | `givenName` / `sn` | |
| `LoginIdAttribute` | `userPrincipalName` | вход по UPN `ivanov@corp.local` |
| `NicknameAttribute` | `displayName` | |
| `PictureAttribute` | `thumbnailPhoto` | |
| `GroupFilter` | `(&(objectClass=group)(cn=MM-*))` | группы → команды |
| `GroupDisplayNameAttribute` / `GroupIdAttribute` | `name` / `objectSid` | |
| `SyncIntervalMinutes` | `60` | |
| `MaxPageSize` | по политике AD (по умолчанию 1000) | |

Для **FreeIPA/ALD Pro** (posixAccount): `IdAttribute=ipaUniqueID/nsuniqueid`,
`UsernameAttribute=uid`, `LoginIdAttribute=uid`, `UserFilter=
(&(objectClass=inetOrgPerson)(uid={0}))`.

### 3.4 Синхронизация групп LDAP → команды/каналы

Уже реализовано в community: `server/channels/jobs/ldap_sync.go`,
`channels/app/group.go` (+ `api4/group.go`): правила «группа AD → члены
команды/канала», поддержка `ReAddRemovedMembers`. После появления
`GetGroup/GetAllGroupsPage` заработает без доработок. Это главный механизм
управления доступом 10k+ сотрудников: ИДdepartment-группами в AD.

### 3.5 Альтернатива/дополнение: SSO через Keycloak

Если в контуре уже есть SSO — вместо/вместе с LDAP: **OpenID Connect** в
community-версии присутствует (`SSOSettings`, Office365/OpenID в
`public/model/config.go`; enterprise добавляет Google/Office365-коннекторы).
Keycloak (или Keycloak-совместимые российские IAM) выступает брокером к AD/SAML.
Плюс: MFA, парольные политики, сессии — всё в IAM, а не в мессенджере.
LDAP-модуль всё равно рекомендуем для автозаполнения профилей и групп.

---

## 4. Русификация

### 4.1 Что уже есть (перевод не пишем с нуля)

| Компонент | Файл перевода | Объём |
|---|---|---|
| Сервер + письма | `server/i18n/ru.json` | 496 КБ (~2 500 ключей) |
| Web-клиент | `webapp/channels/src/i18n/ru.json` (upstream) | 832 КБ |
| Mobile | `mobile/assets/base/i18n/ru.json` | 188 КБ |
| Desktop | `desktop/i18n/ru.json` | 60 КБ |

Механика: сервер — go-i18n (`T()` из `server/public/shared/i18n/translation.go`,
по `Accept-Language`/локали пользователя); клиенты — свои json-каталоги.
Ключи без перевода показываются английским текстом из `en.json`.

### 4.2 Сделано в форке (commit `feat(ru-adaptation)`)

`server/public/model/config.go`, `LocalizationSettings.SetDefaults()`:
дефолт `DefaultServerLocale` и `DefaultClientLocale` — `ru`,
`AvailableLocales` — `ru,en` (валидация в `server/config/utils.go:162` сама
проверит согласованность). Новые пользователи и System Console получают русский
сразу; персонально переключается в Profile → Display.

### 4.3 Что дорасти (чек-лист)

1. **Дозаполнить `ru.json`**: сравнить ключи `en.json` vs `ru.json`
   (скрипт `scripts/` — 20 строк Python), непереведённые ключи отдать бюро
   техписа. Upstream-перевод обновляется — держать в CI-проверке.
2. **Письма** — шаблоны `server/templates/*.html` (тексты шлются уже
   переведёнными через `T()`, см. `server/channels/app/email/email.go`);
   проверить: `deactivate_body`, `email_change_*`, `invite_*`, `password_change_*`,
   `mfa_*`, `signin_change_*`, `welcome_*`. Перевод строк писем — в
   `server/i18n/ru.json` (`api.templates.*`).
3. **Шрифт**: `server/fonts/nunito-bold.ttf` — рендер картинок-«одержимцев»
   (og-image и т.п.). Кириллица в Nunito есть; при ребрендинге заменить на
   корпоративный (лицензия шрифта — проверить!).
4. **Форматы дат/чисел** — Moment/Intl в webapp, локаль передаётся — работает.
5. **Брендинг**: «Mattermost» встречается в строках локализации (не в коде),
   в письмах (`templates/`), в desktop (`package.json` name/productName,
   `resources/` иконки), mobile (`app.json`, `android/app/…strings.xml`,
   `ios/Info.plist`). При внешнем распространении — переименование
   обязательно (товарный знак, раздел 9).

---

## 5. Независимость: все внешние вызовы, найденные в коде

> Цель: сервер и клиенты работают в изолированном контуре без доступа в
> интернет. Ниже — полная карта исходящих соединений версии community.

### 5.1 Сервер

| # | Что | Где в коде | Endpoint | Отключение/замена |
|---|---|---|---|---|
| 1 | Security-bulletin check (раз в 24 ч, шлёт версию, СУБД, число юзеров!) | `server/channels/app/security_update_check.go:21` | `securityupdatecheck.mattermost.com` | **Сделано в форке**: дефолт `EnableSecurityFixAlert=false` + env `MM_SECURITY_UPDATE_CHECK_URL` (внутреннее зеркало-прокси) |
| 2 | Sentry-диагностика | `public/model/config.go:1675` (`LogSettings.EnableDiagnostics`→`EnableSentry`) | `sentry.io` (DSN вшит) | **Сделано**: дефолт `false` |
| 3 | NPS-опросы (плагин) | `public/model/config.go:3638` (`PluginStates[PluginIdNPS]`) | — | **Сделано**: выключен (следует за `EnableDiagnostics`) |
| 4 | Маркетплейс плагинов | `public/model/config.go:271` (`PluginSettingsDefaultMarketplaceURL`) | `api.integrations.mattermost.com` | В config.json: `PluginSettings.MarketplaceURL` → внутренний Nexus (репозиторий плагинов); или `Enable: false` |
| 5 | Push-уведомления MHPNS | `public/model/push_notification.go:31-35`; выбор в `channels/app/notification.go:35` | `push.mattermost.com`, `global.push.mattermost.com`, `us.push.mattermost.com` | `EmailSettings.PushNotificationServer` → свой шлюз (см. 5.4) |
| 6 | Ссылки «Помощь/О программе/Условия/Приватность» | `public/model/config.go:173-177` (`SupportSettingsDefault*Link`) | mattermost.com | В config.json → внутренний портал ИТ (это просто дефолты настроек) |
| 7 | Загрузка предустановленных плагинов (calls, nps, marketplace) | `server/build/manifest.txt`, `channels/app/plugin_install.go` | GitHub Releases при сборке | Сборка в контуре: артефакты в Nexus; убрать из manifest ненужные |
| 8 | Проверка версий клиентами (`/api/v4/system/ping` клиенту сообщает `LatestVersion` — поле сервер берёт из сбора, не из интернета) | `channels/api4/system.go` | — | нет исходящих; поле можно занулить |
| 9 | Скачивание новой версии бинарника (консольная команда upgrade, только Linux) | `platform/services/upgrader/upgrader_linux.go` | `releases.mattermost.com` | Не использовать `mattermost upgrade`; обновляться пакетами/CI. По запросу — env-переопределение по образцу security-check (§8, этап 2) |

Прим: RudderStack-телеметрия в актуальной community-ветке отправкой из OSS-кода
не выполняется (осталась в enterprise/cloud); пунктов 1–3 достаточно.

### 5.2 Desktop

| Что | Где | Отключение |
|---|---|---|
| Автопроверка обновлений | `src/common/config/buildConfig.ts` → `updateNotificationURL: https://releases.mattermost.com/desktop`, `enableUpdateNotifications: true` | **Сделано в форке**: `enableUpdateNotifications: false`. Обновления — через Intune/SCCM/Ansible (MSI из `electron-builder.ts`) |
| Ссылки «Learn More/Academy/Upgrade/Report a problem» | `src/common/constants.ts` (`DEFAULT_HELP_LINK` и др.), меню | Заменить на внутренние URL в `constants.ts` (helpLink поддерживает `null` — пункт меню исчезает) |
| Sentry в крит-ошибках | `src/main/CriticalErrorHandler.ts` | Включается сборкой (`make bundle-webapp`/env) — не включать при сборке контура; либо свой Sentry |
| deeplink `mattermost://` | `allowedProtocols` в buildConfig | не внешняя зависимость |

### 5.3 Mobile

`mobile/assets/base/config.json` — уже нейтрально по умолчанию
(`RudderApiKey: ""`, `SentryEnabled: false`, `DefaultServerUrl: ""`,
`ShowReview: false`). Что менять для контура:
* `WebsiteURL`, `ServerNoticeURL`, `MobileNoticeURL` → внутренние адреса;
* скрыть «Добавить сервер»/онбординг (`ShowOnboarding: false` уже есть) —
  сервер по умолчанию задаётся `DefaultServerUrl`/`DefaultServerName`;
* push-каналы — см. 5.4.

### 5.4 Push-уведомления (самый трудоёмкий пункт)

Мобильный push в Mattermost идёт через сервер → push-шлюз (MHPNS Mattermost) →
FCM/APNs. Для независимости:
1. **Self-hosted push proxy**: открытая реализация HPNS-совместимого шлюза
   (upstream: `mattermost/hpns` — проверить доступность/лицензию; при
   отсутствии — протокол прост: JSON+HMAC, `public/model/push_notification.go`,
   написать свой ~1–2 недели) и указать его в `EmailSettings.PushNotificationServer`.
2. **Российские пуш-каналы**: сборки в RuStore/AppGallery; FCM недоступен на
   устройствах без Google-сервисов → использовать RuStore Push SDK/HMS Push в
   `mobile/android` (нативная обвязка в `app/push/`), свой шлюз рассылает в
   оба бэкенда. iOS: APNs работает без ограничений (push идёт от сервера Apple,
   содержание шифруется HPNS-ключом).
3. **Offline-режим**: push можно отключить вовсе (`EmailSettings
   .PushNotificationContents=Full/Idle/None`, шлюз «»), уведомления только при
   открытом приложении — для полностью изолированных сетей (совпадает с
   «ноутбук+desktop»-сценарием).

### 5.5 Внутренние зависимости (без которых продукт всё равно не соберётся)

Продукт не звонит наружу в runtime (после 5.1–5.4), но **сборка** тянет:
`go mod` (proxy.golang.org), npm-пакеты (registry.npmjs.org), Docker-образы,
GitHub Releases плагинов, Electron-бинари, JDK/Gradle, CocoaPods.
Решение — корпоративные зеркала (Nexus/Artifactory):
`GOPROXY`, `npm config set registry`, `gradle` `repositories { maven { url … } }`,
`electron_mirror`, docker registry-mirror. Часть уже вендорена в mobile
(`libraries/@mattermost/*` — их сборка не требует npm).

---

## 6. Инфраструктура развёртывания (целевая схема)

```
                        ┌──────────── Внутренний контур ────────────┐
 Desktop (MSI/Intune) ─ │  Nginx/HAProxy (TLS, внутр. CA)            │
 Mobile (RuStore/MDM) ─ │  Mattermost Server ×2..N (кластер, peer)   │
 Web (браузер) ──────── │  PostgreSQL 16 (+PgBouncer, реплика)       │
                        │  MinIO/S3 (файлы)   OpenSearch или Bleve   │
                        │  SMTP-релей  RTCD (звонки, self-hosted)    │
                        │  Prometheus+Grafana (метрики /metrics)     │
                        │  AD (LDAP/LDAPS)   Keycloak (SSO, опц.)    │
                        │  Nexus (плагины, артефакты, зеркала сборки)│
                        └────────────────────────────────────────────┘
```

* Конфиг: `config.json` переопределяет все дефолты (см. 5); секреты — из
  внутреннего Vault, не в git.
* Поиск: `BleveSettings` (встроенный, без внешних сервисов) — до ~5 млн
  сообщений; далее OpenSearch (self-hosted) вместо Elasticsearch.
* Звонки: плагин Calls + RTCD — свой сервер, WebRTC внутри контура.
* Kubernetes: официальный mattermost-operator либо Helm; для старта хватит
  2 VM + docker-compose (`server/docker-compose.yaml`).
* Мониторинг: `MetricsSettings.ListenAddress`, job-метрики, алерты Grafana.
* Бэкапы: pg_dump + S3-версионирование; тестовое восстановление по расписанию.
* Обновления форка: cherry-pick из upstream (см. FORK_NOTES.md), кодовая база
  стабильна, breaking-changes — по CHANGELOG major-версий.

---

## 7. Специфика РФ (кратко)

* **Маркетплейги распространения**: desktop — MSI (GPO/Intune/SCCM),
  `electron-builder.ts` уже умеет; mobile — RuStore/AppGoogle Play,
  корпоративный MDM (сборки `mobile/android/app/build.gradle`, подпись своей
  клави чем).
* **Приказы/регуляторы**: 152-ФЗ (данные сотрудников в контуре — соответствует),
  требования по импортозамещению (реестр отечественного ПО — при необходимости
  регистрация форка как продукта компании), ГОСТ-криптография для каналов —
  терминировать на внутренних шлюзах (mTLS/стеганография не требуется),
  ФСТЭК-сертификация — по классу ИСПДн, вопрос к организации, не к коду.
* **Часовые пояса/рабочий календарь**: форматирование уже локализовано;
  «тихие часы» уведомлений — `config.NotificationSettings` (см.
  `public/model/config.go`).

---

## 8. Контрольный список патчей форка

### Этап 1 — дефолты «независимости» (сделано, commit `feat(ru-adaptation)`)

| Файл | Изменение |
|---|---|
| `server/public/model/config.go` | `DefaultServerLocale`/`DefaultClientLocale` = `ru`, `AvailableLocales` = `ru,en`; `LogSettings.EnableDiagnostics` = `false` (влечёт `EnableSentry=false`); `ServiceSettings.EnableSecurityFixAlert` = `false`; NPS-плагин off |
| `server/channels/app/security_update_check.go` | URL из env `MM_SECURITY_UPDATE_CHECK_URL` |
| `desktop/src/common/config/buildConfig.ts` | `enableUpdateNotifications: false` |

### Этап 2 — LDAP без лицензии + обвязка (сделано)

| Что | Где |
|---|---|
| Свободный LDAP-драйвер (логин, JIT-создание, синк профилей, деактивация уволенных, группы, фото из AD, диагностика): `server/channels/ldap/{ldap,connection,users,groups,sync,diagnostics}.go` | реализация раздела 3.2 |
| Подключение в community-сборку без build-тегов | `server/enterprise/rufork_ldap.go` |
| Зависимость `go-ldap/ldap/v3 v3.4.14` | `server/go.mod` (после первого `go mod tidy` допишется go.sum) |
| Снятие лицензионного гейта: `api4/ldap.go` (8 проверок), `app/ldap.go` (SyncLdap, TestLdap*, ...), `app/login.go` (фото из AD) | `if License()...` → `if a.Ldap() == nil` |
| Эталонный конфиг контура (AD/LDAPS, PostgreSQL, MinIO, SMTP, всё внешнее off) | `server/config-example-ru.json` |
| Внутренние ссылки меню desktop | `desktop/src/common/constants.ts` |
| Внутренние URL mobile | `mobile/assets/base/config.json` |
| Аудит внешних вызовов (CI-ready, exit code) | `scripts/audit-external-calls.{ps1,sh}` |
| Полнота перевода en→ru (CI-ready, exit code) | `scripts/check-translation-coverage.{ps1,sh}` |
| Возврат webapp (одна команда) | `scripts/restore-webapp.{ps1,sh}` — инструкция `docs/HOW-IT-WORKS.md` §3 |

### Этап 3 — осталось (по приоритету)

1. Прогнать `go build`/стендовые тесты LDAP-драйвера на реальном AD (код
   написан без компилятора в песочнице — возможны мелкие правки сигнатур).
2. Возврат `webapp/` в репозиторий команды (локально: `scripts\restore-webapp.ps1`,
   затем commit — в песочницу не влез по лимитам размера).
3. CI-конвейер: `audit-external-calls` + `check-translation-coverage` как
   обязательные проверки.
4. Push-уведомления: self-hosted шлюз (§5.4) + RuStore Push SDK в mobile.
5. Ребрендинг: иконки/имена пакетов desktop+mobile, «SiteName: Мост».

---

## 9. Правовые замечания

* **AGPL v3** (сервер): внутреннее использование сотрудниками компании — не
  «распространение», публиковать ничего не обязаны; при отдаче продукта наружу
  (дочерним обществам/заказчикам) — обязаны предоставить исходники модификаций.
  Мы всё равно публикуем их в этом репозитории.
* **`server/enterprise/`** — Mattermost Source Available License: использовать
  в production без коммерческой лицензии нельзя. В форке эти пакеты **не
  собираются** и не используются (см. 3.2 — своя реализация LDAP).
* **Товарный знак**: «Mattermost» — знак Mattermost, Inc. Внутреннее
  использование допустимо; внешнее → ребрендинг («Мост»), включая строки
  локализации, письма, иконки, имена пакетов.
* Desktop/Mobile — Apache 2.0: свободное использование с сохранением NOTICE.
