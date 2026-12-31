/* Root-scoped service worker for offline navigation only.
 *
 * It never intercepts media, API or static asset requests: online playback
 * and the rest of the app behave exactly as before. Only when a same-origin
 * page navigation fails at the network level (for example, while offline) does
 * it answer with the self-contained /offline shell, which lists videos cached
 * in Cache Storage by static/cache.js.
 *
 * Bump SHELL_CACHE whenever static/offline.html or the danmaku runtime inlined
 * into it (danmaku-fx.js / offline-danmaku.js) changes; the install step
 * refreshes the shell from the network when this script itself is updated.
 */
var SHELL_CACHE = 'mikufans-offline-shell-v10';
var SHELL_URL = new URL('/offline', self.location.origin).href;

self.addEventListener('install', function (event) {
    event.waitUntil(
        caches.open(SHELL_CACHE)
            .then(function (cache) {
                return cache.add(new Request(SHELL_URL, { cache: 'reload', credentials: 'same-origin' }));
            })
            .then(function () { return self.skipWaiting(); })
    );
});

self.addEventListener('activate', function (event) {
    event.waitUntil(
        caches.keys()
            .then(function (keys) {
                return Promise.all(keys
                    .filter(function (key) {
                        return key.indexOf('mikufans-offline-shell-') === 0 && key !== SHELL_CACHE;
                    })
                    .map(function (key) { return caches.delete(key); }));
            })
            .then(function () { return self.clients.claim(); })
    );
});

self.addEventListener('fetch', function (event) {
    var request = event.request;
    if (request.method !== 'GET' || request.mode !== 'navigate') return;
    var url = new URL(request.url);
    if (url.origin !== self.location.origin) return;

    event.respondWith((async function () {
        try {
            return await fetch(request);
        } catch (err) {
            var cache = await caches.open(SHELL_CACHE);
            var cached = await cache.match(SHELL_URL);
            if (cached) return cached;
            return new Response(
                '<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">'
                + '<title>Offline</title></head><body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#0f1115;color:#e6e9ef;font-family:Segoe UI,Arial,sans-serif">'
                + '<div style="max-width:420px;padding:24px;text-align:center"><h1 style="font-size:20px;margin:0 0 10px">You are offline</h1>'
                + '<p style="color:#8b93a3;line-height:1.6;margin:0">The offline player is not ready yet. Reconnect to MikuFans and cache a video first.</p></div></body></html>',
                { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8' } }
            );
        }
    })());
});
