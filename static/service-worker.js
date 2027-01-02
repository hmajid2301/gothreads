// The server swaps in the build version, so each deploy installs a fresh worker and drops the old caches.
const VERSION = "__GOTHREADS_VERSION__";
const STATIC_CACHE = `gothreads-static-${VERSION}`;
const PAGES_CACHE = `gothreads-pages-${VERSION}`;
const OFFLINE_URL = "/static/offline.html";
const QUICK_URL = "/quick";
const QUICK_QUEUED_URL = "/quick/queued";
const QUICK_WEAR_URL = "/quick/wear";
const QUEUE_DB = "gothreads-offline";
const QUEUE_STORE = "quick-wear";
const QUEUE_SYNC_TAG = "quick-wear";
const REPLAY_TIMEOUT_MS = 15000;
const RETRY_STATUSES = [401, 403, 408, 409, 429];

const versioned = (path) => `${path}?v=${encodeURIComponent(VERSION)}`;

// Pages load these with ?v=VERSION; lookups match on the path alone so the unversioned offline page finds them too.
const PRECACHE = [
  OFFLINE_URL,
  versioned("/static/css/output.css"),
  versioned("/static/vendor/htmx.org@2.0.11/dist/htmx.min.js"),
  versioned("/static/vendor/htmx-ext-json-enc@2.0.3/json-enc.js"),
  versioned("/static/vendor/htmx-ext-sse@2.2.4/sse.js"),
  versioned("/static/vendor/alpinejs@3.17.6/dist/cdn.min.js"),
  "/static/vendor/fredoka@v17/fredoka-latin.woff2",
  "/static/vendor/nunito@v6/nunito-latin.woff2",
  "/static/favicon.svg",
  "/static/favicon-32x32.png",
  "/static/manifest.webmanifest",
  "/static/icon-192.png",
  "/static/icon-512.png",
  "/static/icon-maskable-512.png",
  "/static/apple-touch-icon.png",
];

const NO_CACHE_HEADERS = ["X-Gothreads-Flash", "X-Gothreads-Update"];

const PRECACHE_PATHS = PRECACHE.map((url) => new URL(url, self.location.origin).pathname);

const UNCACHED_PREFIXES = [
  "/auth/login",
  "/callback",
  "/logout",
  "/login",
  "/health",
  "/mcp",
  "/s/",
  "/version",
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

self.addEventListener("sync", (event) => {
  if (event.tag === QUEUE_SYNC_TAG) {
    event.waitUntil(
      replayQueue().then((drained) => {
        if (!drained) {
          throw new Error("quick log queue not drained");
        }
      }),
    );
  }
});

self.addEventListener("message", (event) => {
  if (event.data === "replay-queue") {
    event.waitUntil(replayQueue());
  }
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) {
    return;
  }

  // Only htmx taps from our own pages; a cross-site form post must reach the network untouched.
  if (
    request.method === "POST" &&
    url.pathname === QUICK_WEAR_URL &&
    request.mode !== "navigate" &&
    request.headers.get("HX-Request") === "true"
  ) {
    event.respondWith(quickWear(request));
    return;
  }

  if (request.method !== "GET") {
    return;
  }

  if (url.pathname === "/logout") {
    event.waitUntil(Promise.all([caches.delete(PAGES_CACHE), clearQueue()]));
    return;
  }

  if (UNCACHED_PREFIXES.some((prefix) => url.pathname === prefix || url.pathname.startsWith(prefix + "/"))) {
    return;
  }

  if ((request.headers.get("Accept") || "").includes("text/event-stream")) {
    return;
  }

  if (PRECACHE_PATHS.includes(url.pathname)) {
    event.respondWith(
      fetch(request).catch(() =>
        caches
          .open(STATIC_CACHE)
          .then((cache) => cache.match(url.pathname, { ignoreSearch: true }))
          .then((cached) => cached || Response.error()),
      ),
    );
    return;
  }

  if (url.pathname.startsWith("/images/")) {
    event.respondWith(cacheFirst(request, PAGES_CACHE));
    return;
  }

  if (request.mode === "navigate" || request.headers.get("HX-Boosted") === "true") {
    const response = networkFirst(request, PAGES_CACHE);
    event.respondWith(response);
    event.waitUntil(response.then(() => Promise.all([warmQuick(url.pathname === QUICK_URL), replayQueue()])));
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
        if (response && response.ok && !NO_CACHE_HEADERS.some((header) => response.headers.has(header))) {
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

function quickWear(request) {
  return request
    .clone()
    .text()
    .then((body) => {
      const entry = { key: crypto.randomUUID(), body, queuedAt: Date.now() };
      const headers = new Headers(request.headers);
      headers.set("Idempotency-Key", entry.key);
      return fetch(request.url, { method: "POST", headers, body, credentials: "same-origin" }).catch(() =>
        queueEntry(entry).then(() => queuedResponse()),
      );
    });
}

function queuedResponse() {
  return caches.match(QUICK_QUEUED_URL, { cacheName: PAGES_CACHE }).then(
    (cached) =>
      cached ||
      new Response('<section id="quick-log"><p role="status">Logged offline · will sync</p></section>', {
        headers: { "Content-Type": "text/html; charset=utf-8" },
      }),
  );
}

// Caches the quick log for offline launches. The queued fragment is refreshed on every quick log
// visit, and the quick log once a day so an offline launch doesn't show yesterday's tiles.
function warmQuick(refreshQueued) {
  return caches.open(PAGES_CACHE).then((cache) =>
    Promise.all(
      [QUICK_URL, QUICK_QUEUED_URL].map((path) =>
        cache.match(path).then((hit) => {
          const stale = path === QUICK_QUEUED_URL ? refreshQueued : hit && cachedBeforeToday(hit);
          if (hit && !stale) {
            return undefined;
          }
          return fetch(path, { credentials: "same-origin", redirect: "manual" })
            .then((response) => {
              if (response.ok && !response.headers.has("X-Gothreads-Flash")) {
                return cache.put(path, response);
              }
              return undefined;
            })
            .catch(() => undefined);
        }),
      ),
    ),
  );
}

function cachedBeforeToday(response) {
  const date = response.headers.get("Date");
  return !date || new Date(date).toDateString() !== new Date().toDateString();
}

let replaying = null;

function replayQueue() {
  if (!replaying) {
    replaying = drainQueue().finally(() => {
      replaying = null;
    });
  }
  return replaying;
}

// Resolves true once the queue is empty; false when the network, session or server says try later.
// Other 4xx replies are final (too old, outfit gone), so those entries are dropped.
async function drainQueue() {
  const entries = await queueRequest("readonly", (store) => store.getAll());
  for (const entry of entries) {
    let response;
    try {
      response = await fetch(QUICK_WEAR_URL, {
        method: "POST",
        credentials: "same-origin",
        redirect: "manual",
        signal: AbortSignal.timeout(REPLAY_TIMEOUT_MS),
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": entry.key,
          "X-Queued-At": new Date(entry.queuedAt).toISOString(),
        },
        body: entry.body,
      });
    } catch {
      return false;
    }
    if (response.type === "opaqueredirect" || RETRY_STATUSES.includes(response.status) || response.status >= 500) {
      return false;
    }
    await queueRequest("readwrite", (store) => store.delete(entry.key));
  }
  return true;
}

function queueEntry(entry) {
  return queueRequest("readwrite", (store) => store.put(entry)).then(() =>
    self.registration.sync ? self.registration.sync.register(QUEUE_SYNC_TAG).catch(() => undefined) : undefined,
  );
}

function clearQueue() {
  return queueRequest("readwrite", (store) => store.clear()).catch(() => undefined);
}

function queueRequest(mode, run) {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open(QUEUE_DB, 1);
    open.onupgradeneeded = () => open.result.createObjectStore(QUEUE_STORE, { keyPath: "key" });
    open.onerror = () => reject(open.error);
    open.onsuccess = () => {
      const db = open.result;
      const tx = db.transaction(QUEUE_STORE, mode);
      const request = run(tx.objectStore(QUEUE_STORE));
      tx.oncomplete = () => {
        db.close();
        resolve(request.result);
      };
      tx.onerror = () => {
        db.close();
        reject(tx.error);
      };
    };
  });
}
