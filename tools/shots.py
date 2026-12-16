#!/usr/bin/env python3
"""Capturas de la interfaz: python3 tools/shots.py [url] [salida]. Requiere playwright + chromium."""
import sys, os
from playwright.sync_api import sync_playwright
URL = sys.argv[1] if len(sys.argv) > 1 else 'http://localhost:8080'
OUT = sys.argv[2] if len(sys.argv) > 2 else '/tmp/shots'
os.makedirs(OUT, exist_ok=True)
VIEWS = ['inicio', 'chats', 'pedidos', 'productos', 'ajustes']
DEV = {'mobile': dict(viewport={'width': 390, 'height': 800}, has_touch=True, is_mobile=True, device_scale_factor=2),
       'land': dict(viewport={'width': 844, 'height': 390}, has_touch=True, is_mobile=True),
       'desk': dict(viewport={'width': 1280, 'height': 800})}
with sync_playwright() as p:
    b = p.chromium.launch()
    for dn, kw in DEV.items():
        for theme in ('light', 'dark'):
            ctx = b.new_context(color_scheme=theme, **kw)
            pg = ctx.new_page()
            errs = []
            pg.on('pageerror', lambda e: errs.append(str(e)))
            pg.on('console', lambda m: errs.append(m.text) if m.type == 'error' else None)
            pg.goto(URL); pg.wait_for_timeout(700)
            for v in VIEWS:
                pg.evaluate(f"location.hash='{v}'"); pg.wait_for_timeout(500)
                pg.screenshot(path=f'{OUT}/{dn}-{theme}-{v}.png')
            print(dn, theme, 'errores:', errs[:4])
            ctx.close()
    b.close()
