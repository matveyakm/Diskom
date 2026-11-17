# =============================================================================
# start-project.ps1 — скрипт запуска проекта Disciplinary Committee (Windows)
# Папка: C:\university\discom\disciplinary-committee
# =============================================================================

$ErrorActionPreference = "Stop"
$ProjectRoot = "C:\university\discom\disciplinary-committee"

Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "  Запуск проекта Disciplinary Committee" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor Cyan

# 1. Проверка, что мы в корне репозитория (или переходим туда)
if (!(Test-Path "$ProjectRoot\docker-compose.base.yaml")) {
    Write-Host "ОШИБКА: не найден корень репозитория по пути $ProjectRoot" -ForegroundColor Red
    exit 1
}

Set-Location $ProjectRoot
Write-Host "Рабочая папка: $ProjectRoot" -ForegroundColor Green

# 2. Проверка Docker
Write-Host "`n[1/5] Проверка Docker..." -ForegroundColor Yellow
$dockerCheck = docker ps 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "Docker не запущен или недоступен." -ForegroundColor Red
    Write-Host $dockerCheck -ForegroundColor Gray
    Write-Host "`nЧТО ДЕЛАТЬ:" -ForegroundColor Yellow
    Write-Host "  1. Откройте меню Пуск -> найдите 'Docker Desktop' -> запустите." -ForegroundColor White
    Write-Host "  2. Дождитесь, пока в трее (рядом с часами) появится значок Docker." -ForegroundColor White
    Write-Host "  3. Когда статус станет 'Docker Desktop is running', запустите этот скрипт снова." -ForegroundColor White
    exit 1
}
Write-Host "Docker работает." -ForegroundColor Green

# 3. Генерация SSL-сертификатов Traefik
Write-Host "`n[2/5] Генерация SSL-сертификатов (pre_traefik.sh)..." -ForegroundColor Yellow
$certCheck = Test-Path "certs/server.key" -and Test-Path "certs/server.crt"
if (-not $certCheck) {
    Write-Host "Сертификаты не найдены, генерируем..." -ForegroundColor Gray
    bash pre_traefik.sh 2>&1
    if ($LASTEXITCODE -ne 0) {
        Write-Host "ОШИБКА при генерации сертификатов." -ForegroundColor Red
        exit 1
    }
    Write-Host "Сертификаты созданы." -ForegroundColor Green
} else {
    Write-Host "Сертификаты уже существуют, пропускаем." -ForegroundColor Gray
}

# 4. Генерация docker-compose.yaml
Write-Host "`n[3/5] Генерация docker-compose.yaml (build-compose.sh)..." -ForegroundColor Yellow
bash build-compose.sh 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "ОШИБКА при генерации docker-compose.yaml." -ForegroundColor Red
    exit 1
}
Write-Host "docker-compose.yaml собран." -ForegroundColor Green

# 5. Генерация db.sh
Write-Host "`n[4/5] Генерация db.sh (build-db.sh)..." -ForegroundColor Yellow
bash source/directory/ms_system_object_directory/build-db.sh 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "ОШИБКА при генерации db.sh." -ForegroundColor Red
    exit 1
}
Write-Host "db.sh собран." -ForegroundColor Green

# 6. Запуск контейнеров
Write-Host "`n[5/5] Запуск контейнеров (docker compose up -d)..." -ForegroundColor Yellow
docker compose up -d 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "ОШИБКА при запуске контейнеров." -ForegroundColor Red
    exit 1
}
Write-Host "Контейнеры запущены." -ForegroundColor Green

# 7. Итоговая информация
Write-Host "`n============================================================" -ForegroundColor Cyan
Write-Host "  ГОТОВО. Проверьте в браузере:" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "  Фронтенд:          https://discom.spbgu.localhost" -ForegroundColor White
Write-Host "                     https://discom.spbgu.90.188.89.63.nip.io" -ForegroundColor White
Write-Host "  Traefik Dashboard: https://dashboard.docker.localhost" -ForegroundColor White
Write-Host "                     (логин: traefik_admin)" -ForegroundColor White
Write-Host "  Jaeger (tracing):  http://localhost:16686" -ForegroundColor White
Write-Host "`nПримечание: браузер предупредит о самоподписанном сертификате" -ForegroundColor Gray
Write-Host "  (нажмите 'Дополнительно -> Перейти на сайт')." -ForegroundColor Gray
Write-Host "============================================================" -ForegroundColor Cyan
