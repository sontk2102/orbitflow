@echo off
chcp 65001 >nul
title OrbitFlow - chay local
cd /d "%~dp0"

echo ============================================
echo   OrbitFlow - Distributed Workflow Engine
echo ============================================
echo.

where docker >nul 2>nul
if errorlevel 1 (
  echo [LOI] Chua thay Docker. Hay cai Docker Desktop roi mo lai file nay.
  echo Tai tai: https://www.docker.com/products/docker-desktop/
  pause
  exit /b 1
)

docker info >nul 2>nul
if errorlevel 1 (
  echo [LOI] Docker Desktop chua chay. Hay mo Docker Desktop, cho den khi hien "Engine running" roi chay lai file nay.
  pause
  exit /b 1
)

echo Dang build va khoi dong OrbitFlow (lan dau se hoi lau)...
docker compose up --build -d
if errorlevel 1 (
  echo [LOI] docker compose up that bai. Xem log o tren.
  pause
  exit /b 1
)

echo Dang cho API san sang...
set /a tries=0
:waitloop
curl -s http://localhost:8080/healthz >nul 2>nul
if not errorlevel 1 goto ready
set /a tries+=1
if %tries% GEQ 30 goto timeout
timeout /t 2 /nobreak >nul
goto waitloop

:timeout
echo [CANH BAO] API chua phan hoi sau 60 giay. Van mo trinh duyet, neu chua duoc hay chay: docker compose logs -f api
goto open

:ready
echo API da san sang.

:open
echo.
echo Mo giao dien: http://localhost:5173
echo Tai khoan demo: demo@orbitflow.local / demo1234
echo Dung he thong: chay DUNG-ORBITFLOW.bat hoac lenh "docker compose down"
echo.
start http://localhost:5173
pause
