#!/usr/bin/env bash
# Datos de prueba para revisar la interfaz (nombres largos, vacíos, alertas). Uso: tools/seed-demo.sh /ruta/data/dropshipper.db
set -e
DB="${1:-/tmp/motordir/data/dropshipper.db}"
sqlite3 "$DB" <<'SQL'
INSERT OR IGNORE INTO contacts(phone,name,stage,unread,last_message_at,last_inbound_at,created_at) VALUES
('573001112233','Ana María de los Ángeles Rodríguez-Villamizar Hernández','interesado',2,datetime('now','-5 minutes'),datetime('now','-5 minutes'),datetime('now','-2 days')),
('573004445566','Luis Pérez','nuevo',0,datetime('now','-3 hours'),datetime('now','-3 hours'),datetime('now','-1 days')),
('573007778899','Carolina','cierre',1,datetime('now','-1 days'),datetime('now','-1 days'),datetime('now','-3 days'));
INSERT INTO messages(phone,direction,sender,kind,body,created_at) VALUES
('573001112233','in','cliente','text','Hola, ¿tienen el producto con envío contra entrega a Bucaramanga? Quisiera saber cuánto demora y si puedo pagar al recibir.',datetime('now','-30 minutes')),
('573001112233','out','ia','text','¡Hola Ana! Sí, hacemos envío contraentrega. Llega en 2 a 4 días hábiles.',datetime('now','-29 minutes')),
('573001112233','in','cliente','text','Perfecto, lo quiero',datetime('now','-5 minutes')),
('573004445566','in','cliente','text','Buenas',datetime('now','-3 hours')),
('573007778899','in','cliente','text','Ya hice el pago',datetime('now','-1 days'));
INSERT INTO alerts(phone,kind,message,created_at) VALUES
('573001112233','handoff','Ana María pide hablar con una persona',datetime('now','-4 minutes')),
('','config','Falta confirmar el costo de un producto',datetime('now','-1 hours'));
SQL
echo seed ok
