package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// The org's own app icon (org.icon_url): the home-screen icon, the browser tab
// icon and the install icons are all made from one PNG or JPEG, so nothing
// org-specific is built into the binary. Until it loads (or if it can't), the
// built-in icons in web/public/icons are served.

const wamIconMaxBytes = 10 << 20

type wamIconSet map[string][]byte // served path (e.g. "icons/icon-192.png") -> PNG

// WamLoadIcon fetches org.icon_url in the background and swaps the icons in
// once it's ready. A failure is logged and the built-in icons stay.
func (s *WamServer) WamLoadIcon(ctx context.Context) {
	src := strings.TrimSpace(s.cfg.Org.IconURL)
	if src == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		set, err := wamBuildIcons(ctx, src)
		if err != nil {
			s.log.Warn("org icon not loaded; using the built-in icons", "icon_url", src, "err", err)
			return
		}
		s.icons.Store(&set)
		s.log.Info("org icon loaded", "icon_url", src)
	}()
}

func (s *WamServer) wamIcon(path string) []byte {
	if p := s.icons.Load(); p != nil {
		return (*p)[path]
	}
	return nil
}

func wamBuildIcons(ctx context.Context, src string) (wamIconSet, error) {
	raw, err := wamReadIcon(ctx, src)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not a PNG or JPEG image: %w", err)
	}
	if b := img.Bounds(); b.Dx() < 64 || b.Dy() < 64 {
		return nil, errors.New("image is smaller than 64×64")
	}
	white := color.RGBA{255, 255, 255, 255}
	set := wamIconSet{}
	for path, spec := range map[string]struct {
		size  int
		scale float64 // how much of the square the logo fills
		bg    *color.RGBA
	}{
		"icons/favicon.png":          {64, 1, nil},
		"icons/icon-192.png":         {192, 1, nil},
		"icons/icon-512.png":         {512, 1, nil},
		"icons/apple-touch-icon.png": {180, 0.86, &white}, // iOS fills transparency with black
		"icons/maskable-512.png":     {512, 0.72, &white}, // Android crops to its own shape
	} {
		var buf bytes.Buffer
		if err := png.Encode(&buf, wamIconImage(img, spec.size, spec.scale, spec.bg)); err != nil {
			return nil, err
		}
		set[path] = buf.Bytes()
	}
	return set, nil
}

func wamReadIcon(ctx context.Context, src string) ([]byte, error) {
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if err != nil {
			return nil, err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", res.StatusCode)
		}
		return wamReadLimited(res.Body)
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return wamReadLimited(f)
}

func wamReadLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, wamIconMaxBytes+1))
	if err == nil && len(b) > wamIconMaxBytes {
		err = errors.New("image is larger than 10 MB")
	}
	return b, err
}

// wamIconImage centres src (scaled to fit scale×size, keeping its aspect) on a
// size×size square, optionally on a solid background.
func wamIconImage(src image.Image, size int, scale float64, bg *color.RGBA) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	if bg != nil {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(*bg), image.Point{}, draw.Src)
	}
	b := src.Bounds()
	box := scale * float64(size)
	w, h := box, box
	if b.Dx() > b.Dy() {
		h = box * float64(b.Dy()) / float64(b.Dx())
	} else {
		w = box * float64(b.Dx()) / float64(b.Dy())
	}
	logo := wamResize(src, max(1, int(w+0.5)), max(1, int(h+0.5)))
	at := image.Pt((size-logo.Bounds().Dx())/2, (size-logo.Bounds().Dy())/2)
	draw.Draw(dst, logo.Bounds().Add(at), logo, image.Point{}, draw.Over)
	return dst
}

// wamResize scales down by averaging the source pixels under each target
// pixel (premultiplied, so transparent edges stay clean).
func wamResize(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sx, sy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	for y := 0; y < h; y++ {
		y0, y1 := b.Min.Y+int(float64(y)*sy), b.Min.Y+max(int(float64(y)*sy)+1, int(float64(y+1)*sy))
		for x := 0; x < w; x++ {
			x0, x1 := b.Min.X+int(float64(x)*sx), b.Min.X+max(int(float64(x)*sx)+1, int(float64(x+1)*sx))
			var r, g, bl, a, n uint64
			for yy := y0; yy < min(y1, b.Max.Y); yy++ {
				for xx := x0; xx < min(x1, b.Max.X); xx++ {
					cr, cg, cb, ca := src.At(xx, yy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			if n > 0 {
				dst.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), uint8(a / n >> 8)})
			}
		}
	}
	return dst
}
