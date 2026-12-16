# Dropshipper en Linux y en iPhone

## Preparar el servidor

1. Accede al VPS por SSH con las credenciales ya autorizadas y comprueba si su arquitectura es `amd64` o `arm64`.
2. Compila desde `motor/` con `GOOS=linux`, la arquitectura del VPS y `CGO_ENABLED=0`. Copia el binario, `negocio.yaml` y `knowledge/` a `/opt/dropshipper`. Mantén los datos en `/var/lib/dropshipper` y los secretos fuera de la carpeta de la aplicación.
3. Crea el usuario de servicio `dropshipper`. Instala `deploy/linux/dropshipper.service` en `/etc/systemd/system/`. Crea `/etc/dropshipper/motor.env` con permisos restrictivos si necesitas variables de entorno. El Motor escucha en `127.0.0.1:8080` y el proxy recibe HTTPS.
4. Sustituye `motor.example.com` por tu dominio y configura el DNS. Usa `deploy/linux/Caddyfile.example` como configuración de referencia. Comprueba el certificado, `/salud`, y que un visitante sin sesión recibe `401` en `/api/contactos`. Mantén el puerto interno fuera del acceso público.

## Migrar sin pisar conversaciones

1. Genera una copia con `motor respaldo`. Comprueba el ZIP y ensaya la restauración en un directorio aparte. Usa un canal de prueba durante este ensayo.
2. Antes del corte, detén el emisor anterior, toma el respaldo final y copia la base y los medios al directorio del servicio. Revisa los mensajes pendientes y comprueba el acceso autenticado antes de habilitar envíos reales.
3. Actualiza el webhook de WhatsApp Cloud al dominio HTTPS. Si usas WhatsApp Web, verifica si el dispositivo necesita una vinculación nueva. Mantén un solo emisor por cuenta.
4. El arranque usa `systemctl enable --now dropshipper`. Consulta `journalctl -u dropshipper` y realiza una prueba con el PC apagado. Para revertir, conserva los mensajes que hayan entrado después del corte.

## Instalar y probar en el iPhone

Abre el dominio HTTPS en Safari y agrégalo a la pantalla de inicio. Prueba el chat asistido, la búsqueda, pedidos y multimedia. El service worker guarda solo recursos estáticos para mostrar una pantalla de desconexión. Las conversaciones requieren conexión al Motor y sesión autenticada.

Antes de un piloto comercial, prueba aislamiento por tienda, restauración verificada, recuperación después de perder conexión, altas y bajas de usuarios y atención de incidentes. El aviso push y las llamadas requieren pruebas propias en las cuentas y dispositivos del piloto.
