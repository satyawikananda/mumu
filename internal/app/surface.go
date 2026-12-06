package app

import (
	"fmt"
	"image"
	"log/slog"

	myui "github.com/egoist/mygo/ui"

	"mumu/internal/player"
	"mumu/internal/video"
)

const (
	// softwareInitialWidth and softwareInitialHeight start the render context
	// before libmpv reports the decoded source size. vo=libmpv does not decode
	// video until a render context exists, so a zero or missing size would
	// deadlock the first frame.
	softwareInitialWidth  = 1280
	softwareInitialHeight = 720
	// softwareMaxWidth and softwareMaxHeight cap the source-size render. The
	// validated software path targets 720p60 and 1080p30; it makes no 1080p60
	// claim.
	softwareMaxWidth  = 1920
	softwareMaxHeight = 1080
)

// createSurface creates the one presentation path for this build. A native
// build keeps the retained view; a software build creates the one bitmap that
// Watch and PiP share.
//
// It runs on the UI thread because SetPicture changes page state. A failed
// surface is returned as ErrPresentation so the caller can fail the session
// instead of playing audio without a picture.
func (a *App) createSurface(
	mode video.Mode,
	engine player.Engine,
	controller *player.Controller,
) (video.Surface, *myui.Bitmap, error) {
	switch mode {
	case video.ModeNative:
		renderer, ok := engine.(player.Renderer)
		if !ok {
			slog.Debug("engine does not expose the native renderer; continuing without a surface")

			return nil, nil, nil
		}

		surface, err := video.New(renderer)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", video.ErrPresentation, err)
		}

		return surface, nil, nil
	case video.ModeSoftware:
		renderer, ok := engine.(player.SoftwareRenderer)
		if !ok {
			slog.Debug("engine does not expose the software renderer; continuing without a surface")

			return nil, nil, nil
		}

		bitmap := myui.NewBitmap(image.NewRGBA(image.Rect(
			0,
			0,
			softwareInitialWidth,
			softwareInitialHeight,
		)))
		surface, err := video.NewSoftware(renderer, video.SoftwareConfig{
			Width:     softwareInitialWidth,
			Height:    softwareInitialHeight,
			MaxWidth:  softwareMaxWidth,
			MaxHeight: softwareMaxHeight,
			Publish:   a.tryPublish,
			Frame: func(frame *image.RGBA) {
				bitmap.Update(frame)
			},
			Generation: func() uint64 {
				return controller.Snapshot().Generation
			},
		})
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", video.ErrPresentation, err)
		}

		a.shell.Watch().SetPicture(bitmap)
		a.shell.PiP().SetPicture(bitmap)

		return surface, bitmap, nil
	default:
		return nil, nil, nil
	}
}

// resizeRender follows the decoded source size on a platform whose presentation
// renders into pixels instead of a native window box. The native surface keeps
// its own aspect handling.
func (a *App) resizeRender(snapshot player.Snapshot) {
	if snapshot.Metadata.Width <= 0 || snapshot.Metadata.Height <= 0 {
		return
	}

	a.mu.Lock()
	surface := a.surface
	a.mu.Unlock()

	sizer, ok := surface.(video.RenderSizer)
	if !ok {
		return
	}
	if err := sizer.SetRenderSize(snapshot.Metadata.Width, snapshot.Metadata.Height); err != nil {
		slog.Debug("resize software presentation", "error", err)
	}
}

// resetPicture clears the previous episode's last frame before a new load. The
// page hides the picture while loading, but the held frame would otherwise show
// for one decode interval when the new state becomes playing.
func (a *App) resetPicture() {
	a.mu.Lock()
	bitmap := a.picture
	a.mu.Unlock()

	if bitmap == nil {
		return
	}
	bitmap.Update(image.NewRGBA(image.Rect(
		0,
		0,
		softwareInitialWidth,
		softwareInitialHeight,
	)))
}

// clearPictures releases the bitmap from both pages. The surface must be
// closed first so no queued frame can publish into it afterwards.
func (a *App) clearPictures() {
	a.shell.Watch().SetPicture(nil)
	a.shell.PiP().SetPicture(nil)
}
