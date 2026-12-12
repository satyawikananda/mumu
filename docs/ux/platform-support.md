# Platform support matrix

Mumu TV ships as a supported native macOS release. Windows x64 and Linux x64
are candidates for v0.2.0; they are not supported releases until the manual
evidence in [testing](../release/testing.md) is recorded. This page tracks UI
behavior and its verification separately from playback and packaging.

Status meanings:

- **Verified** — exercised on the target with a recorded result.
- **Automated** — covered by tests that run on that target or by a
  platform-independent test with an explicit target parameter.
- **Pending** — implemented or expected, but no target GUI run is recorded.
- **Fallback** — the documented behavior when a platform API is unavailable.

## Matrix

| Area | macOS arm64 | Windows x64 | Linux X11 | Linux Wayland | Notes |
|---|---|---|---|---|---|
| Shell, navigation and Control Center | Verified | Pending | Pending | Pending | Native MyGo `ui`; no WebView. |
| Pointer and keyboard focus | Verified | Automated + Pending | Automated + Pending | Automated + Pending | MyGo focus ring and `FocusVisible`; target run still required. |
| Shortcut labels (`Cmd`/`Ctrl`, Enter) | Automated | Automated | Automated | Automated | Labels branch on `runtime.GOOS`; bindings use `ui.Cmd`. |
| Watch chrome auto-hide | Verified | Automated + Pending | Automated + Pending | Automated + Pending | MyGo pointer tracking is the portable path; the AppKit monitor is macOS-only. |
| PiP chrome auto-hide | Verified | Automated + Pending | Automated + Pending | Automated + Pending | Same fallback; a click or key still reveals hidden chrome. |
| Native file dialog | Verified | Pending | Pending | Pending | The dialog is attached to the main window when one exists. |
| Local M3U paths and `file://` | Automated | Automated + Pending | Automated | Automated | Windows drive and UNC conversion is tested with an explicit `goos`. |
| Dark, Light, System appearance | Pending | Pending | Pending | Pending | `mygo.Theme.SetSource` also updates native chrome; `light-dark` background avoids a first-frame flash. Light/System still need a recorded run. |
| Window controls, fullscreen, minimize/restore | Verified | Pending | Pending | Pending | Standard MyGo/OS titlebar; no custom traffic lights. |
| DPI 100/125/150/200% | Pending | Pending | Pending | Pending | MyGo lays out in DIPs; target text and hit-target checks remain. |
| PiP geometry and multiple displays | Pending | Automated + Pending | Pending | Pending | Saved per display; a scale change recenters the frame. Multi-display runs are not recorded. |
| PiP always-on-top | Verified | Pending | Pending | Pending | Linux compositors may override stacking. |
| Native menu bar | macOS default | None | None | None | Windows/Linux use the window controls and standard quit shortcut; no menu is added. |
| Assistive technology | Pending | Pending | Pending | Pending | Labels and roles are native MyGo; no screen-reader run is recorded. |

## Platform notes

### Windows

- Local paths may be drive paths (`C:\...`) or UNC paths (`\\server\share`).
  A `file://` URL is converted before `filepath.Abs` sees it.
- The native titlebar follows the appearance source set by the app.
- Mixed-DPI desktops keep window state in pixels through MyGo. The custom PiP
  geometry stores the display scale and recenters when it changes.
- No application menu is created. Alt+F4, the titlebar close button and the
  native window controls remain the close path.

### Linux

- X11 honors app positioning; Wayland compositors may ignore it. The app still
  clamps a restored PiP frame into the selected work area.
- A MyGo `Panel` uses the layer shell on Wayland only where the compositor
  supports it and `libgtk-layer-shell.so.0` is installed. Elsewhere it is a
  normal window and the compositor decides stacking. Always-on-top is not
  guaranteed.
- `CornerRadius` is a macOS/Windows 11 window feature. Linux keeps the
  compositor's window shape; the floating UI still draws its own transparent
  16:9 content.
- The native file dialog is the desktop's GTK dialog; no custom upload widget
  is used.

## Fallbacks

- If no native activity monitor exists, Watch and PiP still receive MyGo
  pointer positions and input. Hidden chrome returns on movement, click, scroll
  or a player shortcut; the Watch chevron stays as an idle affordance.
- If a compositor ignores window placement or always-on-top, the floating
  player remains a normal resizable window with its own Close and Return
  controls. This must be recorded, not hidden.
- If a bundled font cannot register, the app falls back to the system font.
  The target run records actual typography, not a code claim.

## Evidence

- Automated: `go test ./...`, `CGO_ENABLED=0 go test ./...`, a focused
  `go test -race` on the changed packages, and `go tool mygo vet .`.
- CI: the Linux and Windows headless jobs run the root unit and race suites.
- Manual: [testing](../release/testing.md) and
  [validation](../architecture/validation.md).
