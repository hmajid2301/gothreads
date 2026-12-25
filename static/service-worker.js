const STATIC_CACHE = "gothreads-static-v1";
const PAGES_CACHE = "gothreads-pages-v1";
const OFFLINE_URL = "/static/offline.html";

const PRECACHE = [
  OFFLINE_URL,
  "/static/css/output.css",
  "/static/vendor/htmx.org@2.0.11/dist/htmx.min.js",
  "/static/vendor/htmx-ext-json-enc@2.0.3/json-enc.js",
  "/static/vendor/htmx-ext-sse@2.2.4/sse.js",
  "/static/vendor/alpinejs@3.17.6/dist/cdn.min.js",
  "/static/vendor/fredoka@v17/fredoka-latin.woff2",
  "/static/favicon.svg",
  "/static/favicon-32x32.png",
  "/static/manifest.webmanifest",
  "/static/icon-192.png",
  "/static/icon-512.png",
  "/static/icon-maskable-512.png",
  "/static/apple-touch-icon.png",
];

const UNCACHED_PREFIXES = [
  "/auth/login",
  "/callback",
  "/logout",
  "/login",
  "/health",
  "/mcp",
  "/s/",
];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(STATIC_CACHE).then((cache) => cache.addAll(PRECACHE)));
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys.filter((key) => key !== STATIC_CACHE && key !== PAGES_CACHE).map((key) => caches.delete(key)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.method !== "GET") {
    return;
  }

  const url = new URL(request.url);
  if (url.origin !== self.location.origin) {
    return;
  }

  if (url.pathname === "/logout") {
    event.waitUntil(caches.delete(PAGES_CACHE));
    return;
  }

  if (UNCACHED_PREFIXES.some((prefix) => url.pathname === prefix || url.pathname.startsWith(prefix + "/"))) {
    return;
  }

  if ((request.headers.get("Accept") || "").includes("text/event-stream")) {
    return;
  }

  if (PRECACHE.includes(url.pathname)) {
    event.respondWith(
      fetch(request).catch(() =>
        caches.match(url.pathname, { cacheName: STATIC_CACHE }).then((cached) => cached || Response.error()),
      ),
    );
    return;
  }

  if (url.pathname.startsWith("/images/")) {
    event.respondWith(cacheFirst(request, PAGES_CACHE));
    return;
  }

  if (request.mode === "navigate" || request.headers.get("HX-Boosted") === "true") {
    event.respondWith(networkFirst(request, PAGES_CACHE));
  }
});

function cacheFirst(request, cacheName) {
  return caches.open(cacheName).then((cache) =>
    cache.match(request.url).then((cached) => {
      const refresh = fetch(request)
        .then((response) => {
          if (response && response.ok) {
            cache.put(request.url, response.clone());
          }
          return response;
        })
        .catch(() => cached || offlineResponse());
      return cached || refresh;
    }),
  );
}

function networkFirst(request, cacheName) {
  return caches.open(cacheName).then((cache) =>
    fetch(request)
      .then((response) => {
        if (response && response.ok && !response.headers.has("X-Gothreads-Flash")) {
          cache.put(request.url, response.clone());
        }
        return response;
      })
      .catch(() => cache.match(request.url).then((cached) => cached || offlineResponse())),
  );
}

function offlineResponse() {
  return caches.open(STATIC_CACHE).then((cache) =>
    cache.match(OFFLINE_URL).then(
      (offline) =>
        offline ||
        new Response("You're offline.", {
          status: 503,
          statusText: "Offline",
          headers: { "Content-Type": "text/plain; charset=utf-8" },
        }),
    ),
  );
}
