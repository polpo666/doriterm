# Ports and browsers

Two hc capabilities (cores that advertise `net` and `browser` in `hello.features`; an older core
there is `unsupported` with code `needs_hc`, and its hint names the update).

```js
const forward = await dt.net.forward(3000, { on: "build-box" })  // { id, url, port, close, closed }
const stream = await dt.net.connect(5432, { on: "build-box", onData: (bytes) => {} })
```

`url` is `http://127.0.0.1:<port>` here, serving build-box's localhost:3000 until `close()`, until
this process ends, or until the line to build-box is lost. Nothing is reachable until build-box's
owner lists the port in `forward_ports` in its own hc config.toml (else `wrong_state`, code
`not_allowed`, hint naming the key). `{ socket: true }` listens on a 0600 Unix socket instead
(`forward.socket`); `{ private: true }` refuses a 127.0.0.1 listener on a host marked
`shared_host` (code `shared_host`). A stream's `write(bytes)` resolves once hc gave credit for every byte;
`close()` ends it. Only loopback ports, never another host.

The browser pane runs on the pane's machine (hc `browser.*`, headless Chromium over its debugging
pipe, no port opened). Address it by the pane address `"<machine>/<tab>/<pane>"`:

```js
await dt.browser.host("build-box/tb3/p7", { url: "http://localhost:3000" })  // { id, pid, started }
const cdp = await dt.browser.stream("build-box/tb3/p7", { onData })          // NUL-terminated CDP
await dt.browser.share("build-box/tb3/p7")   // only its opener; until then others get not_shared
await dt.browser.list({ on: "build-box" }); await dt.browser.close("build-box/tb3/p7")
```

The omowright Page comes from omowright itself, built on `stream`:
`const page = await connectDoriterm({ pane: "build-box/tb3/p7" })` (the SDK loads no code by name).

Every client of one browser (the person's view, each agent) has its own CDP session and sees only
what it opened. `stream` (and so `connectDoriterm`) refuses a pane another agent holds (`wrong_state`, code
`held`) and wait while a person has the pane focused (`focusWaitMs`, default 5 minutes, then
`held`). Events: `browser` with `{ id, event, actor }` (`opened`, `closed`, `connected`,
`disconnected`, `navigated` with `url`, `focus` with `focused`); `actor` is the agent's terminal
or `{ kind: "client" }`.
