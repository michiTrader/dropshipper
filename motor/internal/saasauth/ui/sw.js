// Scoped to /saas/. Network only; never stores account data or credential pages.
self.addEventListener('fetch',event=>{
 const url=new URL(event.request.url);
 if(event.request.method!=='GET'||event.request.mode!=='navigate'||url.origin!==self.location.origin||!url.pathname.startsWith('/saas/'))return;
 event.respondWith(fetch(event.request,{cache:'no-store'}).catch(()=>new Response(
 '<!doctype html><html lang="es"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Sin conexión</title><body><main><h1>Sin conexión</h1><p>Conéctate a internet para acceder a Dropshipper.</p><a href="/saas/">Reintentar</a></main></body></html>',
 {status:503,headers:{'Content-Type':'text/html; charset=utf-8','Cache-Control':'no-store','Content-Security-Policy':"default-src 'none'; base-uri 'none'; frame-ancestors 'none'"}})));
});
