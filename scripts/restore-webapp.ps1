# restore-webapp.ps1 — вернуть web-клиент (webapp/) в снапшот форка «Мост».
#
# Web-клиент (~8 800 файлов, 116 МБ) не вошёл в снапшот из-за лимитов размера
# (см. docs/FORK_NOTES.md). Скрипт скачивает его из upstream mattermost-server
# ровно на том коммите, с которого сделан форк сервера (bcc9ce5e), и кладёт в:
#     <корень репо>\server\webapp\
#
# Запуск из корня репозитория (c:\github\most):
#     powershell -ExecutionPolicy Bypass -File scripts\restore-webapp.ps1
#
# Опции:
#     -Ref <commit>   — другой коммит/ветка upstream (по умолчанию bcc9ce5e)
#     -KeepTemp       — не удалять временную папку (для отладки)
param(
    [string]$Ref = "bcc9ce5e",
    [string]$RepoUrl = "https://github.com/mattermost/mattermost-server.git",
    [switch]$KeepTemp
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$dest = Join-Path $root "server\webapp"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) "mm-webapp-$Ref"

Write-Host "== «Мост»: восстановление webapp/ из $RepoUrl ($Ref)"

if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
    throw "git не найден в PATH. Установите Git for Windows: https://git-scm.com/download/win"
}
if (Test-Path $dest) {
    Write-Host "!! $dest уже существует — сначала удалите её, если хотите заменить."
    exit 1
}
if (Test-Path $tmp) { Remove-Item -Recurse -Force $tmp }

git clone --depth 1 --filter=blob:none --no-checkout $RepoUrl $tmp
if ($LASTEXITCODE -ne 0) { throw "git clone завершился с кодом $LASTEXITCODE" }

# Тянем ровно зафиксированный коммит; если GitHub отклонил SHA — берём master.
git -C $tmp fetch --depth 1 origin $Ref
if ($LASTEXITCODE -ne 0) {
    Write-Host "!! коммит $Ref не удалось скачать, беру origin/master (проверьте совместимость!)"
    git -C $tmp fetch --depth 1 origin master
}
git -C $tmp checkout FETCH_HEAD
if ($LASTEXITCODE -ne 0) { throw "git checkout завершился с кодом $LASTEXITCODE" }

$src = Join-Path $tmp "webapp"
if (-not (Test-Path $src)) { throw "в $Ref нет каталога webapp/ — неверный upstream?" }

robocopy $src $dest /E /NFL /NDL /NJH /NJS /NP
if ($LASTEXITCODE -ge 8) { throw "robocopy завершился с кодом $LASTEXITCODE" }

if (-not $KeepTemp) { Remove-Item -Recurse -Force $tmp }

$count = (Get-ChildItem -Recurse -File $dest | Measure-Object).Count
$size = [math]::Round(((Get-ChildItem -Recurse -File $dest | Measure-Object Length -Sum).Sum / 1MB), 0)
Write-Host ""
Write-Host "Готово: $count файлов (~$size МБ) в server\webapp\"
Write-Host "Перевод веб-клиента:  server\webapp\channels\src\i18n\ru.json"
Write-Host ""
Write-Host "Зафиксировать в своём репозитории (чтобы команда больше не качала):"
Write-Host "    git add server/webapp"
Write-Host "    git commit -m `"feat(webapp): import webapp @$Ref`""
Write-Host "    git push"
