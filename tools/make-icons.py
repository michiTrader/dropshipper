"""Genera los iconos PNG de la PWA a partir de icon.svg e icon-maskable.svg (requiere playwright)."""
import asyncio, pathlib
from playwright.async_api import async_playwright
W = pathlib.Path(__file__).resolve().parent.parent / 'motor/internal/api/web'
async def main():
    a, m = (W / 'icon.svg').read_text(), (W / 'icon-maskable.svg').read_text()
    async with async_playwright() as p:
        b = await p.chromium.launch()
        for name, svg, size in [('icon-192.png', a, 192), ('icon-512.png', a, 512), ('icon-maskable-512.png', m, 512), ('apple-touch-icon.png', m, 180)]:
            pg = await b.new_page(viewport={'width': size, 'height': size})
            await pg.set_content(f'<style>html,body{{margin:0;background:transparent}}svg{{width:{size}px;height:{size}px;display:block}}</style>' + svg)
            await pg.screenshot(path=str(W / name), omit_background=True)
            await pg.close()
        await b.close()
asyncio.run(main())
