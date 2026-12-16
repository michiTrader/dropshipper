@echo off
title Drop Shipper
cd /d "%~dp0"
echo ============================================
echo   DROP SHIPPER - compila + Motor + ngrok + navegador
echo ============================================
echo.

where go >nul 2>&1
if not errorlevel 1 (
    pushd "%~dp0motor"
    go build -o motor-next.exe ./cmd/motor
    if errorlevel 1 (
        popd
        echo No se pudo compilar. El Motor anterior sigue disponible.
        pause
        exit /b 1
    )
    popd
)

echo Cerrando motores anteriores...
taskkill /F /IM motor.exe >nul 2>&1
taskkill /F /IM ngrok.exe >nul 2>&1
ping -n 3 127.0.0.1 >nul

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

echo.
echo Arrancando el Motor...
start "Motor Dropshipper" /D "%~dp0motor" "%~dp0motor\motor.exe"
ping -n 4 127.0.0.1 >nul

echo Arrancando el tunel ngrok...
if exist "C:\Users\EQUIPO\ngrok\ngrok.exe" (
    start "ngrok" /D "C:\Users\EQUIPO\ngrok" "C:\Users\EQUIPO\ngrok\ngrok.exe" http 8080
) else (
    echo   (ngrok no encontrado en C:\Users\EQUIPO\ngrok, sigo sin tunel)
)

echo.
echo Esperando a que el panel responda en el puerto 8080...
powershell -NoProfile -Command "for($i=0;$i -lt 40;$i++){try{$c=New-Object Net.Sockets.TcpClient;$c.Connect('127.0.0.1',8080);$c.Close();exit 0}catch{Start-Sleep -Seconds 1}}; exit 1"

if errorlevel 1 (
    echo.
    echo El panel no respondio en 40 segundos. Revisa la ventana del Motor.
    pause
    exit /b 1
)

echo.
echo Direccion publica de ngrok (webhook de WhatsApp):
powershell -NoProfile -Command "for($i=0;$i -lt 15;$i++){try{$t=(Invoke-RestMethod http://127.0.0.1:4040/api/tunnels -TimeoutSec 2).tunnels | Where-Object {$_.public_url -like 'https*'} | Select-Object -First 1; if($t){'   ' + $t.public_url + '/webhook/whatsapp'; exit 0}}catch{}; Start-Sleep -Seconds 1}; '   (aun conectando, mirala en ngrok o en el panel > Conexiones)'"

echo.
echo Panel listo. Abriendo el navegador...
start "" "http://localhost:8080/"
echo.
echo Listo. NO cierres las ventanas negras del Motor ni de ngrok.
echo Puedes cerrar esta ventana.
ping -n 11 127.0.0.1 >nul
exit /b 0
