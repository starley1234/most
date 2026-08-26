# Как всё устроено и что сделать у себя на компьютере

Этот документ — для разработчика/админа, который открыл репозиторий первый раз.
Без «знания Mattermost», по-русски, с конкретными путями и командами для
`c:\github\most` (Windows). Для Linux/macOS команды продублированы bash-вариантом.

---

## 1. Из чего состоит «Мост» (3 приложения + 1 веб-клиент)

```
                        ┌──────────────────────────────────────────────┐
                        │              СЕРВЕР (Go-бинарник)            │
                        │  c:\github\most\server\                      │
Пользователь ──────────►│  слушает :8065 (HTTP API + WebSocket)        │
                        │  хранит всё в PostgreSQL + MinIO/S3          │
                        │  раздаёт веб-клиент и письма, пуш-уведомления│
                        └───────▲──────────────▲──────────────▲────────┘
                                │              │              │
              ┌─────────────────┘              │              └────────────────┐
              │                              веб-клиент                        │
   ДЕСКТОП (Windows/macOS/Linux)        (браузер, webapp/ —                   МОБИЛЬНЫЕ
   c:\github\most\desktop\              «вкладка» внутри сервера)             (Android/iOS)
   Electron: окно с табами              НЕ входит в снапшот — см. §3          c:\github\most\mobile\
   серверов, автообновления выключены                                          React Native
```

Простыми словами:

* **Сервер** — «мозг»: пользователи, команды, каналы, сообщения, файлы, права.
  Один бинарный файл `mattermost.exe`, конфиг `config.json` рядом с ним.
* **Desktop** — просто «упакованный браузер» (Electron): открывает веб-клиент
  сервера, добавляет системные уведомления, трей, авто-старт. Сам ничего не хранит.
* **Mobile** — полноценное приложение на React Native, говорит с сервером по
  тому же API (`/api/v4`).
* **webapp** — веб-интерфейс, который сервер отдаёт браузеру. Он же встроен в
  desktop. Это единственная большая часть, которой **нет в репозитории** (116 МБ
  не влезли в снапшот) — возвращается одной командой, см. §3.

## 2. Что где лежит (карта папок)

| Папка в `c:\github\most\` | Что это | Что вам важно внутри |
|---|---|---|
| `server\` | Go-сервер (upstream `mattermost-server`) | `config-example-ru.json` — эталонный конфиг; `channels\ldap\` — **наш LDAP-драйвер**; `i18n\ru.json` — перевод сервера; `api\` — OpenAPI-спеки |
| `desktop\` | Electron-клиент | `src\common\config\buildConfig.ts` — серверы по умолчанию, обновления; `i18n\ru.json` — перевод |
| `mobile\` | React Native-клиент | `assets\base\config.json` — URL'ы по умолчанию; `assets\base\i18n\ru.json` — перевод |
| `docs\` | Документация форка | `RU-ADAPTATION.md` — полный план адаптации; `FORK_NOTES.md` — состав снапшота |
| `scripts\` | Скрипты | `restore-webapp.ps1` (§3), `audit-external-calls.ps1` (§6), `check-translation-coverage.ps1` (§7) |

## 3. Первый шаг: дотянуть webapp (веб-клиент) — куда встанет и как

**Куда переместится:** в `c:\github\most\server\webapp\` (стандартное место
upstream — сервер при сборке кладёт её в бинарник/рядом).

**Команды** (PowerShell из корня репо):

```powershell
cd c:\github\most

# 1) забрать эту ветку (если ещё не)
git fetch origin
git checkout arena/01a01ebb-most
git pull

# 2) скачать webapp ровно на том же коммите, что и сервер (bcc9ce5e)
powershell -ExecutionPolicy Bypass -File scripts\restore-webapp.ps1

# 3) (рекомендую) зафиксировать, чтобы коллеги не качали повторно:
git add server/webapp
git commit -m "feat(webapp): import webapp @bcc9ce5e"
git push
```

Скрипт: клонирует upstream во временную папку, копирует только `webapp\`
(≈8 800 файлов, ~116 МБ) в `server\webapp\`, удаляет временные файлы и
печатает подсказку. Если GitHub не отдаст конкретный коммит — возьмёт `master`
и предупредит.

Без webapp сервер соберётся и будет работать для **desktop/mobile** клиентов,
но браузерный интерфейс и System Console (веб-админка) будут недоступны —
поэтому этот шаг первый.

## 4. Как работает LDAP-интеграция (новое в форке)

Что было: в бесплатной части Mattermost есть «вилка» для LDAP (`einterfaces/ldap.go`,
кнопки в админке, синхронизация), но сам «драйвер» — платный закрытый модуль.
Что сделали мы: написали свой драйвер на открытой библиотеке `go-ldap`
(лицензия MIT), он лежит в `server\channels\ldap\` (~1 300 строк Go).

```
вход сотрудника «ivanov@corp.local» + пароль AD
        │
        ▼
server/channels/app/login.go ──► a.Ldap() ──это что?──► наша реализация:
                                                server/channels/ldap/users.go
        1. ищем в AD по LoginIdAttribute (userPrincipalName)
        2. пробуем «bind» = логин DN+пароль в AD (пароль НЕ хранится у нас)
        3. первого вошедшего — создаём в БД (JIT): ФИО, email, фото из AD
        4. далее каждые SyncIntervalMinutes минут фоновый job (jobs-механизм
           Mattermost) сверяет AD ↔ БД: новые/уволенные/переименованные
```

Подключение — без хаков: пакет регистрирует себя при старте сервера
(`server\enterprise\rufork_ldap.go` → `init()` → `app.RegisterLdapInterface`).
Все лицензионные проверки LDAP в API сняты (`channels\api4\ldap.go`,
`channels\app\ldap.go`) — функция проверяет только «а есть ли драйвер».

Настройка — раздел `LdapSettings` в `config.json` (готовый образец для MS AD —
`server\config-example-ru.json`; объяснение каждого атрибута —
`docs\RU-ADAPTATION.md` §3.3). Проверить соединение можно кнопкой в
System Console → Authentication → LDAP/AD.

**Статус кода:** первая рабочая версия, написана без запуска компилятора в
песочнице. Перед боевым стендом обязательно:
`cd server` → `go mod tidy` (дотянет go-ldap) → `go build ./cmd/mattermost` →
прогнать на тестовом AD. Возможны мелкие правки сигнатур.

## 5. Как собрать всё локально (после §3)

Нужны: Go 1.26+, Node.js 20+ (LTS), Git. Для мобильных — JDK 17 + Android
Studio / Xcode.

```powershell
# Сервер (бинарник server\bin\mattermost.exe)
cd c:\github\most\server
go mod tidy                      # один раз: дотянуть зависимости (в т.ч. go-ldap)
go run ./cmd/mattermost          # или: go build -o bin\mattermost.exe ./cmd/mattermost
# конфиг: скопируйте config-example-ru.json → config.json, заполните пароли

# Desktop (установщик в desktop\release\)
cd c:\github\most\desktop
npm ci
npm run build                    # дальше — по desktop\README.md (electron-builder)

# Mobile (APK/IPA)
cd c:\github\most\mobile
npm ci
# Android: cd android && .\gradlew.bat assembleRelease   (подпись — android\app\build.gradle)
```

Для полностью офлайн-сборки (без npmjs/googlesource) — зеркала Nexus/Artifactory,
см. `docs\RU-ADAPTATION.md` §5.5 и §6.

## 6. Проверка «независимости» (нет ли внешних вызовов)

```powershell
cd c:\github\most
powershell -ExecutionPolicy Bypass -File scripts\audit-external-calls.ps1
```

Скрипт ищет по всем исходникам адреса внешних сервисов (mattermost.com,
push-шлюзы, sentry, rudderstack) и печатает каждый файл. Ожидаемый результат
после наших патчей — несколько упоминаний в закомментированных/выключенных
местах; всё, что реально звонит наружу, отключено дефолтами (см.
`docs\RU-ADAPTATION.md` §5, таблица с колонкой «сделано»).

## 7. Проверка перевода

```powershell
powershell -ExecutionPolicy Bypass -File scripts\check-translation-coverage.ps1
```

Покажет % переведённых ключей для server/desktop/mobile (+webapp, если он
уже скачан). Непереведённые ключи клиент показывает по-английски — их можно
добавлять в `ru.json` постепенно.

## 8. Обновление форка из upstream

Когда выйдет новая версия Mattermost и захочется её забрать:

```powershell
cd c:\github\most
git clone --depth 1 https://github.com/mattermost/mattermost-server c:\temp\mm-new
robocopy c:\temp\mm-new\server .\server\ /MIR /XD .git ^&^& (осторожно: сотрёт наши правки!)
```

Правильный путь — cherry-pick: наши правки сосредоточены в 12 файлах
(список в `docs\RU-ADAPTATION.md` §8 + новый каталог `server\channels\ldap\`),
переносите их поверх свежего upstream вручную. Webapp обновляется повторным
запуском `restore-webapp.ps1 -Ref <новый-коммит>`.

## 9. Быстрая шпаргалка (всё, что выше, в 6 командах)

```powershell
cd c:\github\most
git pull
powershell -ExecutionPolicy Bypass -File scripts\restore-webapp.ps1
cd server ; go mod tidy ; go build -o bin\mattermost.exe ./cmd/mattermost
copy config-example-ru.json config.json   # и заполнить пароли
..\scripts\audit-external-calls.ps1
```
