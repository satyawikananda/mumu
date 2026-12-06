//go:build (darwin && arm64) || ((windows || linux) && amd64)

package libmpv

import (
	"fmt"
	"sync"

	mpv "github.com/gen2brain/go-mpv"

	"mumu/internal/player"
)

var (
	_ player.SoftwareRenderer      = (*Engine)(nil)
	_ player.SoftwareFrameRenderer = (*softwareRender)(nil)
)

// softwarePixelFormat is the libmpv software render format. Every supported
// target is little-endian, so the bytes are R, G, B and an unused fourth byte;
// RenderRGBA fills that byte with opaque alpha so MyGo can sample the pixels as
// premultiplied RGBA.
const softwarePixelFormat = "rgb0"

// NewSoftwareRenderContext creates a CPU render context for this engine's
// client. The engine must have been configured with "libmpv" video output
// before the client started.
//
// The context reuses the existing client and decoder. A second call for the
// same engine fails with player.ErrRenderActive; Free the first one first.
func (e *Engine) NewSoftwareRenderContext() (player.SoftwareFrameRenderer, error) {
	if !renderingEnabled(e.cfg) {
		return nil, fmt.Errorf("%w: video output is %q", player.ErrRenderDisabled, e.cfg.VideoOutput)
	}

	e.softwareMu.Lock()
	defer e.softwareMu.Unlock()

	if e.ctx.Err() != nil {
		return nil, player.ErrClosed
	}
	if e.software != nil {
		return nil, player.ErrRenderActive
	}

	context, err := e.client.NewRenderContextSW()
	if err != nil {
		return nil, fmt.Errorf("create libmpv software render context: %w", err)
	}

	render := &softwareRender{context: context}
	e.software = render

	return render, nil
}

// softwareRender adapts one libmpv software render context to
// player.SoftwareFrameRenderer.
type softwareRender struct {
	context *mpv.RenderContext
	free    sync.Once
}

// SetUpdateCallback registers fn, which mpv calls from its own thread.
func (r *softwareRender) SetUpdateCallback(fn func()) {
	r.context.SetUpdateCallback(fn)
}

// Update reports whether a new frame is ready to render.
func (r *softwareRender) Update() bool {
	return r.context.Update()&mpv.RenderUpdateFrame != 0
}

// RenderRGBA renders the current frame into dst as premultiplied RGBA with
// opaque alpha.
//
// dst must hold at least stride*height bytes, and stride must hold one RGBA
// row. The renderer writes the whole destination rows; padding between them is
// left untouched.
func (r *softwareRender) RenderRGBA(width, height, stride int, dst []byte) error {
	rowBytes, err := rgbaRowBytes(width, height, stride, len(dst))
	if err != nil {
		return err
	}

	if err := r.context.RenderSW(width, height, stride, softwarePixelFormat, dst); err != nil {
		return fmt.Errorf("render software frame: %w", err)
	}

	makeOpaque(dst[:stride*height], rowBytes, stride, height)

	return nil
}

// Free destroys the render context once. It must run before the engine closes
// and before the last rendered frame is handed to another goroutine.
func (r *softwareRender) Free() {
	r.free.Do(r.context.Free)
}

// rgbaRowBytes validates a destination for RenderRGBA and returns the number of
// bytes in one pixel row.
func rgbaRowBytes(width, height, stride, length int) (int, error) {
	if width <= 0 || height <= 0 {
		return 0, fmt.Errorf("%w: render size %dx%d", player.ErrInvalid, width, height)
	}

	rowBytes := 4 * width
	if stride < rowBytes {
		return 0, fmt.Errorf("%w: stride %d for a %d-pixel row", player.ErrInvalid, stride, width)
	}
	if length < stride*height {
		return 0, fmt.Errorf("%w: buffer %d bytes for %dx%d at stride %d", player.ErrInvalid, length, width, height, stride)
	}

	return rowBytes, nil
}

// makeOpaque fills the unused fourth byte of every rgb0 pixel with opaque
// alpha, so MyGo reads the frame as premultiplied RGBA. It leaves row padding
// untouched.
func makeOpaque(pixels []byte, rowBytes, stride, height int) {
	for y := range height {
		row := pixels[y*stride : y*stride+rowBytes]
		for i := 3; i < len(row); i += 4 {
			row[i] = 0xFF
		}
	}
}
