// Only gate the combined launcher. Standalone Vite can run without Go.
if (process.env.STASH_WAIT_FOR_SERVER === "1") {
  const url = "http://127.0.0.1:8080/"
  const deadline = Date.now() + 90_000
  while (true) {
    const response = await fetch(url, {
      method: "HEAD",
      signal: AbortSignal.timeout(1000),
    }).catch(() => null)
    if (response?.ok) break
    if (Date.now() >= deadline) {
      console.error(`Stash did not start at ${url}. Check the dev:server output.`)
      process.exit(1)
    }
    await Bun.sleep(100)
  }
}
