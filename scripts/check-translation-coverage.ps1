# check-translation-coverage.ps1 — полнота русского перевода (en vs ru).
#
# Запуск из корня репозитория:
#     powershell -ExecutionPolicy Bypass -File scripts\check-translation-coverage.ps1
#
# Коды выхода: 0 — порог пройден, 1 — ниже порога (используйте в CI).
# Порог: -MinPercent 90 (по умолчанию).
param(
    [double]$MinPercent = 90
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

$pairs = @(
    @{ Name = "server";  En = "$root\server\i18n\en.json";  Ru = "$root\server\i18n\ru.json" },
    @{ Name = "desktop"; En = "$root\desktop\i18n\en.json"; Ru = "$root\desktop\i18n\ru.json" },
    @{ Name = "mobile";  En = "$root\mobile\assets\base\i18n\en.json"; Ru = "$root\mobile\assets\base\i18n\ru.json" },
    @{ Name = "webapp (после restore-webapp)"; En = "$root\server\webapp\channels\src\i18n\en.json"; Ru = "$root\server\webapp\channels\src\i18n\ru.json" }
)

function Get-LeafKeys($node, $prefix) {
    $keys = @()
    if ($null -eq $node) { return $keys }
    if ($node -is [System.Management.Automation.PSCustomObject]) {
        foreach ($p in $node.PSObject.Properties) {
            $keys += Get-LeafKeys $p.Value ($prefix + "." + $p.Name)
        }
    } else {
        $keys += $prefix
    }
    return $keys
}

$failed = $false
foreach ($pair in $pairs) {
    if (-not (Test-Path $pair.En)) {
        Write-Host ("{0,-12} пропущен (файл en не найден: {1})" -f $pair.Name, $pair.En)
        continue
    }
    $enKeys = Get-LeafKeys (Get-Content $pair.En -Raw | ConvertFrom-Json) ""
    $ruKeys = if (Test-Path $pair.Ru) { Get-LeafKeys (Get-Content $pair.Ru -Raw | ConvertFrom-Json) "" } else { @() }
    $ruSet = @{}
    foreach ($k in $ruKeys) { $ruSet[$k] = $true }

    $missing = @($enKeys | Where-Object { -not $ruSet.ContainsKey($_) })
    $total = $enKeys.Count
    $covered = $total - $missing.Count
    $pct = if ($total -gt 0) { [math]::Round(100.0 * $covered / $total, 1) } else { 100 }
    $mark = if ($pct -ge $MinPercent) { "OK " } else { "НИЖЕ ПОРОГА" }
    if ($pct -lt $MinPercent) { $failed = $true }
    Write-Host ("{0,-12} переведено {1}/{2} ({3}%) {4}" -f $pair.Name, $covered, $total, $pct, $mark)
    if ($missing.Count -gt 0 -and $missing.Count -le 20) {
        $missing | ForEach-Object { Write-Host "    нет перевода: $_" }
    } elseif ($missing.Count -gt 20) {
        Write-Host "    нет перевода: $($missing.Count) ключей (первые 20):"
        $missing | Select-Object -First 20 | ForEach-Object { Write-Host "    нет перевода: $_" }
    }
}

if ($failed) { exit 1 } else { exit 0 }
