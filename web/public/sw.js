// Only handle the app entry point. Media, API calls and live events bypass this worker.
self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.mode !== "navigate" || request.method !== "GET") return;
  const url = new URL(request.url);
  url.search = "";
  if (url.href !== self.registration.scope) return;

  event.respondWith(
    fetch(request).catch(
      () =>
        new Response(
          `<!doctype html>
      <html lang="en">
      <meta charset="utf-8">
      <meta name="viewport" content="width=device-width, initial-scale=1">
      <title>Stash · Offline</title>
      <style>
        body { margin:0; min-height:100svh; display:grid; place-items:center;
          background:#101011; color:#f5f5f5; font:16px/1.5 system-ui }
        main { padding:24px; max-width:24rem; text-align:center }
        h1 { font-size:1.5rem }
        p { color:#a2a2aa; margin-bottom:2rem }
        a { background:#ff763d; color:#101011; padding:12px 22px;
          border-radius:10px; font-weight:600; text-decoration:none }
      </style>
      <main>
        <h1>Can’t reach Stash</h1>
        <p>Check your connection and make sure the server is running.</p>
        <a href="./">Try again</a>
      </main>
      </html>`,
          {
            headers: {
              "Content-Type": "text/html; charset=utf-8",
              "Cache-Control": "no-store",
            },
          },
        ),
    ),
  );
});
