# Acceso privado del piloto SaaS
Modo independiente de servicios de identidad externos. La opción de Google
permanece separada en código, pero no se configura en este piloto. No es un
sistema comercial de registro multiusuario; hay un único titular local que
puede crear varios negocios, sin vincular cuentas Google ni datos legados.

Usar exclusivamente una clave aleatoria de 256 bits (64 caracteres hex),
no una contraseña elegida por el usuario. En el VPS, administrador autorizado:
```bash
sudo bash deploy/linux/init-pilot-auth.sh https://DOMINIO-HTTPS-VALIDADO
```
El script se niega a sobrescribir auth.env, guarda sólo SHA-256 de la clave
en /etc/dropshipper/auth.env con permisos 0600 y la muestra una sola vez en
la terminal privada. No copiar la clave al chat, Git, URL, logs o capturas;
guardarla en un gestor de contraseñas. SHA-256 sólo es apropiado aquí porque
la clave se genera criptográficamente con 256 bits, no para contraseñas humanas.

El binario exige exactamente un modo. En modo privado, Google no se consulta
y sus endpoints están deshabilitados. Se crea una identidad estable separada
y se revocan sus sesiones al reiniciar el servicio, preservando negocios.
Las sesiones se emiten como cookies opacas Secure/HttpOnly/SameSite, expiran
en 24 horas y se revocan al cerrar sesión; los datos se mantienen en una
base independiente. Modo Google y piloto rechazan las sesiones del otro modo.
Los intentos inválidos tienen respuesta genérica y 429 tras 20 fallos/minuto;
una clave válida no queda bloqueada por una inundación externa. No hay alta
de usuarios ni restablecimiento público. Para rotar la clave, un administrador
debe sustituir únicamente el digest en el archivo privado y reiniciar.

No enviar la clave hasta verificar HTTPS extremo a extremo, proxy local
confiable que no acepte encabezados reenviados arbitrarios y origen exacto.
No exponer el puerto 18081 ni modificar el Motor legado. Proteger acceso al
listener del proxy desde el gateway autorizado; no habilitar webhooks,
integraciones ni datos reales durante este piloto. El acceso privado no
permite eludir condiciones de APIs externas o usar sus servicios.

Pruebas: go test de tenancy/saasauth/saascloud/saasweb; prueba DOM con
DS_DOM_TEST=1 DS_PILOT_UI=1 y Chromium opcional DS_BROWSER_TEST=1 DS_PILOT_UI=1.
