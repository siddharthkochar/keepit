// Keeps the app's own files so it opens quickly. Saved items and API answers are never cached.
const CACHE = 'keepit-__VERSION__';
const FILES = __FILES__;

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(FILES)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((n) => n.startsWith('keepit-') && n !== CACHE).map((n) => caches.delete(n))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  // What others share may be taken back at any time: never kept.
  if (url.pathname.startsWith('/shared/')) return;
  if (e.request.method !== 'GET' || url.origin !== location.origin || !FILES.includes(url.pathname)) return;
  const stored = () => caches.open(CACHE).then((c) => c.match(url.pathname));
  // The page itself: newest first, the kept copy when the server cannot be reached.
  if (url.pathname === '/') e.respondWith(fetch(e.request).catch(async () => (await stored()) ?? Response.error()));
  else e.respondWith(stored().then((hit) => hit ?? fetch(e.request)));
});
