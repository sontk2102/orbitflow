@echo off
chcp 65001 >nul
title OrbitFlow - dung local
cd /d "%~dp0"
echo Dang dung OrbitFlow (du lieu Postgres van giu trong volume)...
docker compose down
echo Da dung. Muon xoa sach du lieu demo: docker compose down -v
pause
