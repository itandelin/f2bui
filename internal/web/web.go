package web

var IndexHTML = []byte(`<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>f2bui</title>
    <link rel="stylesheet" href="/assets/app.css">
  </head>
  <body>
    <main class="shell">
      <aside class="nav" aria-label="Primary">
        <div class="brand">f2bui</div>
        <a href="/app">Overview</a>
        <a href="/app">Jails</a>
        <a href="/app">Bans</a>
        <a href="/app">Logs</a>
        <a href="/app">Reports</a>
        <a href="/app">Settings</a>
      </aside>
      <section class="workspace">
        <header>
          <p>Local Server Management UI</p>
          <h1>f2bui</h1>
        </header>
        <section class="panel">
          <h2>Service shell ready</h2>
          <p>The embedded web UI is served by the f2bui backend.</p>
        </section>
      </section>
    </main>
  </body>
</html>`)

var assets = map[string][]byte{
	"app.css": []byte(`:root{color-scheme:light dark;font-family:Inter,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;background:#f4f5f3;color:#17211b}body{margin:0}.shell{min-height:100vh;display:grid;grid-template-columns:220px 1fr}.nav{background:#132018;color:#eef4ef;padding:24px 18px;display:flex;flex-direction:column;gap:10px}.brand{font-weight:700;font-size:22px;margin-bottom:18px}.nav a{color:#cbd8cf;text-decoration:none;padding:8px 10px;border-radius:6px}.nav a:hover{background:#26372d;color:white}.workspace{padding:32px;max-width:1100px}.workspace header p{margin:0;color:#58645d}.workspace h1{font-size:40px;margin:4px 0 28px}.panel{background:#fff;border:1px solid #d9ded9;border-radius:8px;padding:24px;box-shadow:0 1px 2px rgba(20,30,24,.05)}.panel h2{margin:0 0 8px;font-size:20px}.panel p{margin:0;color:#59625d}@media(max-width:720px){.shell{grid-template-columns:1fr}.nav{position:static;flex-direction:row;overflow:auto;padding:14px}.brand{margin:0 10px 0 0;font-size:18px}.workspace{padding:20px}.workspace h1{font-size:32px}}`),
}

func Asset(name string) ([]byte, bool) {
	content, ok := assets[name]
	return content, ok
}
