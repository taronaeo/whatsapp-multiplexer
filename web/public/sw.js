// Service worker: makes the app installable and opens it instantly from the
// home screen. Only the app shell (page, scripts, styles, icons) is cached;
// API calls, sign-in and live updates always go to the server.
const WAM_CACHE = 'wam-shell-v1';

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(WAM_CACHE).then((c) => c.addAll(['/', '/icons/icon-192.png'])));
  self.skipWaiting();
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== WAM_CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (e) => {
  const req = e.request;
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== location.origin) return;
  if (/^\/(api|auth|ws)(\/|$)/.test(url.pathname)) return;

  // Pages: network first so a new version shows up at once; the cached page when offline.
  if (req.mode === 'navigate') {
    e.respondWith(
      fetch(req)
        .then((res) => {
          if (res.ok) caches.open(WAM_CACHE).then((c) => c.put('/', res.clone()));
          return res;
        })
        .catch(() => caches.match('/'))
    );
    return;
  }

  // Built assets are content-hashed, so a cached copy is always right.
  if (url.pathname.startsWith('/assets/') || url.pathname.startsWith('/icons/')) {
    e.respondWith(
      caches.match(req).then(
        (hit) =>
          hit ||
          fetch(req).then((res) => {
            if (res.ok) {
              const copy = res.clone();
              caches.open(WAM_CACHE).then((c) => c.put(req, copy));
            }
            return res;
          })
      )
    );
  }
});
