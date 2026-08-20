# audit-external-calls.ps1 — поиск оставшихся внешних (интернет-) вызовов в коде.
# Цель изолированного контура: НОЛЬ обращений к внешним сервисам из runtime-кода.
#
# Запуск из корня репозитория:
#     powershell -ExecutionPolicy Bypass -File scripts\audit-external-calls.ps1
#
# Коды выхода: 0 — чисто, 1 — есть находки (используйте в CI).
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

# Домены, которые считаем внешними зависимостями runtime.
$domains = @(
    "securityupdatecheck.mattermost.com",
    "push.mattermost.com",
    "hpns-de.mattermost.com",
    "global.push.mattermost.com",
    "us.push.mattermost.com",
    "push-test.mattermost.com",
    "api.integrations.mattermost.com",
    "marketplace.integrations.mattermost.com",
    "releases.mattermost.com",
    "docs.mattermost.com",
    "academy.mattermost.com",
    "forum.mattermost.com",
    "support.mattermost.com",
    "mattermost.com/pl",
    "sentry.io",
    "ingest.rudderstack.com"
)

# Метаданные третьих сторон — не runtime-код.
$exclude = @(
    "\.git\", "node_modules\", "go\.sum", "package-lock\.json", "CHANGELOG",
    "LICENSE", "NOTICE", "docs\FORK_NOTES.md", "docs\RU-ADAPTATION.md",
    "scripts\", "config-example-ru.json"
)

$hits = 0
foreach ($d in $domains) {
    # -s: по одному вхождению на файл; -i: без учёта регистра.
    $found = Get-ChildItem -Recurse -File "$root\server", "$root\desktop", "$root\mobile" -ErrorAction SilentlyContinue |
        Where-Object {
            $p = $_.FullName
            -not ($exclude | Where-Object { $p -like "*$_*" })
        } | Select-String -SimpleMatch -Pattern $d -List
    foreach ($f in $found) {
        $rel = $f.Path.Substring($root.Length + 1)
        Write-Host "ВНЕШНИЙ ВЫЗОВ: $rel  [$d]"
        $hits++
    }
}

if ($hits -eq 0) {
    Write-Host "OK: внешних runtime-вызовов не найдено."
    exit 0
}
Write-Host ""
Write-Host "Найдено файлов с внешними вызовами: $hits"
Write-Host "Каждую находку: выключить дефолтом, вынести в конфиг или заменить внутренним адресом"
Write-Host "(как это сделано в docs/RU-ADAPTATION.md, раздел 5)."
exit 1
