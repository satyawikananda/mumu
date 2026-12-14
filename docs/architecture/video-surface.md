# Video presentation

The presentation port lives in `internal/player`; its implementations live in
`internal/video`. Watch and PiP screens live in `internal/ui`, and `internal/app`
chooses and owns the one implementation. macOS uses a retained `NSOpenGLView`
under the MyGo surface. Windows/amd64 uses a software bitmap by default and
Linux/amd64 keeps it behind the `mumu_swpresent` build tag. macOS OpenGL is
deprecated, so the native adapter stays isolated and replaceable.

## Ownership

```text
ui (MyGo)        dispatches intents, never touches GL or pixels
  └─ app         composition root: chooses native or bitmap presentation
       ├─ player.Controller        playback state machine (one session)
       ├─ player.Renderer/FrameRenderer   native render port
       ├─ player.SoftwareRenderer         software render port
       └─ video.Surface            retained native view or bitmap presenter
```

- `player` declares the ports and imports nothing native.
- `libmpv` implements the ports on the existing client. One engine keeps one
  client and at most one render context; nothing creates a second decoder, a
  second stream load or an external process.
- The native adapter owns the retained `NSOpenGLView`, its `NSOpenGLContext` and
  the drawing thread.
- The software adapter owns the bounded frame pump around `internal/video/sw`
  and never calls the engine synchronously.

## Threading

| Goroutine | Responsibility |
|---|---|
| main (AppKit) | `video.New`, `Attach`, `Detach`, `SetFrame`, `Close`, all widget work |
| render thread (`runtime.LockOSThread`) | GL context current, `Render`, `ReportSwap`, `Update`, `Free` |
| libmpv pump (existing) | every client call, event wait, property poll |
| mpv callback thread | `SetUpdateCallback` fn: one non-blocking channel send |

The render callback may only signal. `render.h` forbids client calls or waits
from the render thread, so drawing and control never share a goroutine.

Two locks guard the drawable: a Go mutex and the native `CGLLockContext`.
AppKit also touches the drawable. An earlier capture produced a native SIGSEGV
with the Go mutex alone. Lock order is always Go mutex, then CGL.

The context is made current before each render, and after every drawable
change, because `clearDrawable`/`setView:` detach it.

## Attach and Detach (native)

`Surface` has two drawable transitions, and neither changes the session:

```text
Attach(window, frame)  add retained view → clearDrawable → setView: → apply frame
Detach()               removeFromSuperview → clearDrawable → drawable size 0
```

- The app keeps two attachment facts: the view is in the **main window** or in
  the **PiP window**. Moving to PiP clears the main flag, returning sets it
  again, and a closed window clears it. The flag is the only guard for `Detach`,
  so a navigation detach can never pull the drawable out of the floating player.
- Attachment follows the **playback state**, not only navigation. The view is
  attached while the player reports `playing`, `buffering` or `paused` and
  detached for `loading`, `error`, `stopping`, `stopped` and idle — and, in the
  main window, only while Watch is the current page. A paused frame is the
  picture, so its surface stays. Buffering keeps the last frame and shows its
  overlay above it.
- The state change and the drawable change happen in one UI-thread closure, and
  the drawable change comes first. `Attach`/`Detach` must be on the main thread;
  the app calls them from `Window.Update`, never from a worker.
- `Detach` keeps the view object, the `NSOpenGLContext`, the render context and
  the render thread alive. It is the navigation path and the overlay path: when
  the viewer leaves Watch or the player stops presenting frames, the surface
  stops covering another page or MyGo's overlay without a stream reload.
- A later `Attach` rebinds the same view with `setView:`, recomputes the backing
  pixels from the new window's `backingScaleFactor` and signals the render
  thread, so frames resume. No second view, context, render context or player is
  created.
- The drawable size becomes `0, 0`, so the render thread skips every frame:
  nothing calls GL or AppKit and nothing is logged per frame. Audio keeps
  playing; the stream is untouched.
- `Detach` is idempotent and a no-op before the first `Attach`. `SetFrame` while
  detached returns `ErrNotAttached` and does not remember the frame; the next
  `Attach` applies the frame it is given.
- `Close` still works from a detached state: it stops the render thread, frees
  the render context on that thread, then releases the view and context.
- Both transitions take the Go mutex and then the CGL lock, so a detach waits for
  the frame in flight instead of racing it. A blocked detach lasts at most one
  frame.

### Hosted under MyGo's surface

The production presentation places the retained view **under** MyGo's surface
instead of over the content view. `Attach` moves it with
`addSubview:positioned:relativeTo: NSWindowBelow`, relative to the
`MyGoSurfaceView` it finds among the content view's subviews. When that view is
absent, as in a test window or a future MyGo rename, it falls back to the old
above-content ordering and logs one debug line instead of failing playback.

The Watch and PiP views paint their root transparent, so video shows through
pixels MyGo leaves empty and MyGo keeps all pointer input: it never placed the
view itself, so its hit test does not hand the pointer to the video view.
`SyncDrawable` runs after attach, layout, resize or a move between windows,
because the app lays the view out and the drawable must follow the hosted
bounds.

Loading and terminal error remain detached: their full-window panels do not
want a stale frame behind them. Buffering, paused and playing stay attached.

## Software bitmap bridge (Windows/Linux, experimental)

`video.NewSoftware` implements the same `Surface` port for a UI bitmap:

- `Attach`/`Detach` toggle frame publication; there is no native view handle.
- `SetFrame` is a no-op because the page draws the bitmap with `Fit(Contain)`.
- `internal/video/sw` owns the one render context, three bounded buffers and the
  newest-frame slot.
- The app updates one `ui.Bitmap` on `Window.Update`; pixels stay held until the
  next `Bitmap.Update`.
- `SetRenderSize` follows the decoded source size, capped at 1920x1080 and never
  upscaled.
- A frame carries its playback generation; an older generation is released
  instead of drawn.
- `Close` stops the presenter and releases outstanding frames before the player
  engine closes.

This path is compiled for `windows/amd64` by default and for `linux/amd64` with
`mumu_swpresent`. Default Linux builds report `ModeUnsupported`. It has no
target GUI evidence yet; see [ADR 0001](adr/0001-software-rendering.md).

## Lifetime

Teardown order is not negotiable:

```text
surface.Close()      stop render thread → free render context on its thread
                     → remove view, clear drawable, release view and context
controller.Close(ctx) → engine.Close → client.TerminateDestroy
```

Freeing the render context after the client is destroyed is undefined
behaviour, so the app must close the surface first. `Surface.Close` is
idempotent; it blocks only until the render thread has finished.

A render failure does not kill the app. The render thread reports one error on
`Surface.Errors()` and stops; the app shows a playback error and tears down in
the order above. If the CGL lock cannot be taken during cleanup, the context is
logged as unreleased instead of crashing or hanging the process.

## App seam

For the native implementation, the surface takes an `NSWindow` handle and a
frame in window DIPs. The frame's origin is the **top-left of the content
view**, y growing downwards; the darwin adapter flips it for AppKit's
bottom-left space. `mygo.Rectangle` is already in DIPs, so no manual scaling is
needed. The bitmap implementation ignores the handle and frame.

```go
// main thread, inside mygo.App.WhenReady or the Watch page's first layout
mode := video.Available()
output := "null" // no presentation: control, events and metrics still work
if mode != video.ModeUnsupported {
    output = "libmpv" // the only value that owns a frame loop
}

engine, err := libmpv.New(libmpv.Config{VideoOutput: output})
if err != nil {
    // show the runtime error; do not play audio-only
}

controller := player.New(engine)

var surface video.Surface
switch mode {
case video.ModeNative:
    surface, err = video.New(engine.(player.Renderer))
case video.ModeSoftware:
    // one bitmap shared by Watch and PiP; its page draws Fit(Contain)
    bitmap := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720)))
    surface, err = video.NewSoftware(engine.(player.SoftwareRenderer), video.SoftwareConfig{
        Width: 1280, Height: 720, MaxWidth: 1920, MaxHeight: 1080,
        Publish: app.tryPublish, // UI-thread dispatch
        Frame:   func(frame *image.RGBA) { bitmap.Update(frame) },
    })
    watchPage.SetPicture(bitmap)
    pipPage.SetPicture(bitmap)
}
if err != nil {
    // fail the session and clean up; never keep an invisible audio-only player
}

content := win.ContentBounds() // device-independent pixels
area := video.Rect{X: 0, Y: 0, W: float32(content.Width), H: float32(content.Height) - controlsHeight}
if err := surface.Attach(win.NativeHandle(), video.Fit(area, 16.0/9.0)); err != nil {
    // the window is closing or has no content view
}

// resize (main thread, from Window.OnResize); native only, bitmap is a no-op
_ = surface.SetFrame(video.Fit(newArea, 16.0/9.0))

// leaving Watch or losing the presenting state (main thread)
_ = surface.Detach() // no view over Discover, Library, Settings or an overlay; session lives

// returning to Watch while frames present (main thread)
_ = surface.Attach(win.NativeHandle(), video.Fit(area, 16.0/9.0)) // same view or bitmap

// renderer failures, any goroutine
select {
case err, ok := <-surface.Errors():
    if ok {
        // close the surface/presenter, show the error, then close the player
    }
default:
}

// shutdown (main thread)
surface.Close()
controller.Close(ctx)
```

`Attach` reparents the retained native view and rebinds the drawable, so calling
it again on a re-shown window is supported. For a bitmap surface it only toggles
publication. Native `SetFrame` returns `ErrNotAttached` before the first `Attach`
and while detached; the bitmap implementation ignores it. Off-main calls return
`ErrNotMainThread`; they never touch AppKit.

Attach before the first `Play`, or on the same layout pass that reveals the
video area: with no drawable the render thread skips frames and nothing is
presented, even though audio continues.

`Detach` is the navigation and overlay exit, not a shutdown: the player keeps
playing and the next `Attach` reuses the same session. On a build without a
native adapter `New` fails with `ErrUnsupported`, so there is nothing to detach;
the headless engine is unaffected.

`vo=null` remains a valid headless engine. Rendering requires
`Config.VideoOutput == "libmpv"`; anything else fails with
`player.ErrRenderDisabled` before any native object is created.

## Scope

The surface does not create a second player, implement PiP window policy or
claim sustained frame delivery. `Fit` is a helper only; mpv keeps its own aspect
handling inside the returned frame.

The software bitmap path is the default on windows/amd64 and flag-gated with
`mumu_swpresent` on linux/amd64. It lives in `internal/video/software.go`,
`internal/video/sw` and `cmd/swspike`; its platform decision is
[ADR 0001](adr/0001-software-rendering.md). The spike command remains the
measurement harness, not a release path.
