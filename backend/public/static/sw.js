const CACHE = 'enote-shell-v91';
const SHELL = [
  '/',
  '/static/css/app.css',
  '/static/css/app-v2.css',
  '/static/css/app-v3.css',
  '/static/fonts/lora-var-vietnamese.woff2',
  '/static/fonts/lora-var-latin.woff2',
  '/static/img/empty-list.svg',
  '/static/img/empty-search.svg',
  '/static/img/empty-transcript.svg',
  '/static/js/app.js',
  '/static/img/brand-mark-192.png',
  '/static/img/brand-mark.svg',
  '/static/img/brand-mark-onred.svg',
  '/static/manifest.json',
  '/vendor/js/htmx.min.js', '/vendor/js/htmx-ws.js', '/vendor/js/alpine.min.js',
  '/vendor/js/chart.umd.min.js', '/vendor/css/all.min.css',
  '/vendor/fonts/be-vietnam-pro.css', '/vendor/fonts/jetbrains-mono.css'
];

self.addEventListener('install', (e) => {
  e.waitUntil(
    caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k.startsWith('enote-shell-') && k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (e) => {
  if (e.request.method !== 'GET') return;
  const url = new URL(e.request.url);
  if (url.origin !== self.location.origin ||
      !(url.pathname === '/' || url.pathname.startsWith('/static/') || url.pathname.startsWith('/vendor/') || url.pathname.startsWith('/static/img/brand-mark'))) return;
  e.respondWith((async () => {
    const cache = await caches.open(CACHE);
    try {
      const response = await fetch(e.request);
      if (response.ok) await cache.put(e.request, response.clone());
      return response;
    } catch (_) {
      return await cache.match(e.request) || new Response('Nội dung chưa có khi ngoại tuyến. Hãy kết nối mạng và thử lại.', {status: 503, headers: {'Content-Type': 'text/plain; charset=utf-8'}});
    }
  })());
});
