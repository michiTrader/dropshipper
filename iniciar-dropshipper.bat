@echo off
title Dropshipper - Motor + ngrok
echo ============================================
echo   Dropshipper Motor + tunel ngrok
echo   Panel:  http://localhost:8080
echo   Webhook: https://handlebar-nursing-stainless.ngrok-free.dev/webhook/whatsapp
echo ============================================
echo.
echo Cerrando motores anteriores...
taskkill /F /IM motor.exe >nul 2>&1
taskkill /F /IM ngrok.exe >nul 2>&1
timeout /t 2 >nul

if exist "%~dp0motor\motor-next.exe" (
    "%~dp0motor\motor-next.exe" -dir "%~dp0motor" respaldo
    if errorlevel 1 (
        echo Fallo el respaldo. Se conserva el ejecutable anterior.
        if exist "%~dp0motor\motor.exe" start "Motor Dropshipper" /D "%~dp0motor" "%~dp0motor\motor.exe"
        if exist "C:\Users\EQUIPO\ngrok\ngrok.exe" start "ngrok" /D "C:\Users\EQUIPO\ngrok" "C:\Users\EQUIPO\ngrok\ngrok.exe" http 8080
        pause
        exit /b 1
    )
    move /Y "%~dp0motor\motor-next.exe" "%~dp0motor\motor.exe" >nul
    if errorlevel 1 (
        echo No se pudo aplicar la actualizacion. Cierra el Motor y vuelve a abrir este acceso.
        pause
        exit /b 1
    )
)

if exist "%~dp0motor\data\activar-aprobacion-automatica.pendiente" (
    pushd "%~dp0motor"
    motor.exe negocio poner autonomia.auto_aprobar_pedidos si
    if not errorlevel 1 del "data\activar-aprobacion-automatica.pendiente"
    popd
)

echo Arrancando el Motor...
start "Motor Dropshipper" cmd /c "cd /d %~dp0motor && motor.exe"
timeout /t 3 >nul

echo Arrancando el tunel ngrok...
start "ngrok" cmd /c "cd /d C:\Users\EQUIPO\ngrok && ngrok.exe http 8080"

echo.
echo Listo. Abre el panel en http://localhost:8080
echo NO cierres las dos ventanas negras que acaban de abrirse.
echo.
pause
