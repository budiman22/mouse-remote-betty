---
name: mouse-remote-windows
description: Control a Windows PC's mouse and keyboard and read its screen through Mouse Remote Betty v4.8, a single .exe agent over Tailscale with a unique per-computer token the owner gives their AI agent. Use to open and operate desktop apps (schematic tools, programmers, bench software) while the owner does the hands-on work.
---

# Mouse Remote Betty v4.8

## What it is
A single Windows `.exe` (Go, no dependencies, no black console window) that
lets the AI agent move/click the mouse, type, and screenshot the owner's PC
over Tailscale. It listens only on the PC's Tailscale IP (100.64.0.0/10),
port 8765, and only accepts requests carrying that computer's unique token.
It has **no ability to delete files, run programs, or read disk contents** —
only mouse, keyboard, screenshot, window list, and window focus.

Behaviour is Tailscale-like: install once and it keeps itself ready.

- **Autostart on by default**: first run registers itself to start at Windows
  login. After the PC is switched off and on again and the owner logs in,
  the agent is already running quietly in the tray — nothing to open.
  The owner can untick "Jalan sendiri saat Windows login" in its window;
  that choice is remembered and not overwritten.
- **Closing the window does not stop it**: the X button only hides the
  window to the system tray (Bengkel C komputer icon, bottom-right near the
  clock). Left-click the tray icon to toggle the window; if the icon is missing, double-click the Desktop shortcut or call `/show` to force the window visible.
- **Stopping is explicit**: the **Hentikan** button in the main window
  (with confirmation) or right-click tray icon → **Hentikan**. Only then
  does the agent exit.
- **Desktop shortcut**: `Mouse Remote Betty v4.8` is created automatically (older version shortcuts on the Desktop are removed, only one remains)
  on first run of this version; the window also has a
  "Buat Shortcut di Desktop" button to recreate it if the .exe moves.
- The window (Indonesian) shows running status, the Tailscale address
  `http://100.x.x.x:8765/`, last activity, and the visible version (v4.8).
  Every fix ships with a distinct filename and a visible in-app version.
- One copy only: opening the .exe again shows the already-running copy's
  window (including one hidden in the tray).

Proven on the owner's PC 2026-12-31: after a restart and login, with
nothing opened by hand, ping answered `version=4.4`, screenshot and mouse
position worked.

## Install (owner, once)
1. Install Tailscale on the Windows PC and sign in.
2. Stop any old Mouse Remote version first (same port 8765).
3. Double-click `MouseRemoteBetty-v4.8.exe`. SmartScreen may warn because
   the .exe is unsigned: **More info → Run anyway** if the file came from a
   trusted source.
4. Pairing: the token is never shown in the window. Click **Salin Token**
   to copy it, then give the address + token only to the AI agent trusted
   with this PC. An old v3 token in
   `%LOCALAPPDATA%\MouseRemoteBetty\token.txt` is reused automatically, so
   an existing pairing keeps working. **Token Baru** (with confirmation)
   rotates it; the old token dies immediately.

## Control (AI agent)
Set `MOUSE_IP` (the PC's Tailscale IP) and `MOUSE_TOKEN`, then use
`scripts/mouse.sh`:

- `mouse.sh ping` — reachability, screen size, token origin, tray, version
  (e.g. `OK screen=1920x1080 token=lama tray=ada window=tampil version=4.8`)
- `mouse.sh shot` — screenshot to /tmp/win-shot.png; read it before clicking
- `mouse.sh windows` — list open windows (`pid<TAB>process<TAB>title`)
- `mouse.sh focus "title=Orion"` — bring a window to front by title substring
- `mouse.sh click x=960 y=540` — also `rclick`, `dclick`, `move`
- `mouse.sh drag x1=.. y1=.. x2=.. y2=..`, `mouse.sh scroll x=.. y=.. n=-3`
- `mouse.sh type "text=hello"`, `mouse.sh key "keys={ENTER}"`
  (SendKeys syntax; `{TAB}`, `%{TAB}` Alt+Tab, `^{s}` Ctrl+S)
- `mouse.sh pos` — current mouse position

Protocol: plain `GET http://<tailscale-ip>:8765/<endpoint>` with the token
**only** in the `Authorization: Bearer <token>` header (since v4.5; a
`?token=` in the URL is rejected with 400 so tokens never land in logs).
Endpoints `/ping /shot /move /click /rclick /dclick /drag /scroll /type
/key /pos /windows /focus /show`. `/show` forces the agent window
visible (remote recovery if the tray icon vanished); `/windows`
always lists the agent's own window, marked `[sembunyi di tray]`
when hidden, and `/focus` can target it. Wrong token → 403. Rate limit per source IP:
50 req/s general, 5 req/s for `/shot` (excess → 429). Parameters are
strictly validated (coordinates inside the screen, `/type` ≤2000 chars,
`/key` ≤500, `/focus` title ≤200) — invalid → 400 with the reason, never
silently zero. A failed `/shot` returns HTTP 500 with the reason in the
body, never an empty reply. If a new token cannot be saved to disk the
agent refuses to start its server and shows why in its window.

From a Muse VM, requests go through the Tailscale tunnel proxy (port 3130);
the helper uses it when `HTTPS_PROXY` is set, and connects directly
otherwise. No relay machine is needed.

## Working rules
- Screenshot first, click second, screenshot again to prove the result.
  Never click blind on coordinates from an old screenshot; windows move.
- One action at a time on consequential screens (programmers, erase/write
  buttons). Name the button you are about to click to the owner first when
  it writes, erases, or deletes.
- **Never delete files without the owner's explicit yes** for that deletion.
- **No customer-phone work without staging** agreed with the owner first.
- The token is a credential: **never print it** in chat, logs, or shared
  files; keep it in a local token file / environment only.
- The owner can stop everything at any moment with **Hentikan** (window
  button or tray menu). Respect a stop immediately; do not restart the
  agent remotely.
- Division of labour that works: AI opens apps, reads schematics, traces
  nets, circles points on screenshots; owner solders, probes, connects
  cables, and makes final decisions.
