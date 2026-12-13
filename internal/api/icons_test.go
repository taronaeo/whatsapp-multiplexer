package api

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestWamBuildIcons(t *testing.T) {
	// A red circle on transparency, like a typical round logo.
	src := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			if (x-150)*(x-150)+(y-150)*(y-150) < 150*150 {
				src.Set(x, y, color.NRGBA{230, 60, 20, 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	set, err := wamBuildIcons(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"icons/favicon.png": 64, "icons/icon-192.png": 192, "icons/icon-512.png": 512, "icons/apple-touch-icon.png": 180, "icons/maskable-512.png": 512}
	for p, size := range want {
		img, err := png.Decode(bytes.NewReader(set[p]))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Fatalf("%s is %v, want %d", p, b, size)
		}
	}
	// iOS icon: opaque corners (white), logo colour in the middle.
	apple, _ := png.Decode(bytes.NewReader(set["icons/apple-touch-icon.png"]))
	if _, _, _, a := apple.At(0, 0).RGBA(); a != 0xffff {
		t.Fatal("apple-touch-icon corner should be opaque")
	}
	if r, g, _, _ := apple.At(90, 90).RGBA(); r>>8 < 200 || g>>8 > 100 {
		t.Fatalf("apple-touch-icon centre should be the logo colour, got r=%d g=%d", r>>8, g>>8)
	}
	// Tab icon keeps the transparent corners.
	fav, _ := png.Decode(bytes.NewReader(set["icons/favicon.png"]))
	if _, _, _, a := fav.At(0, 0).RGBA(); a != 0 {
		t.Fatal("favicon corner should stay transparent")
	}

	if _, err := wamBuildIcons(context.Background(), filepath.Join(t.TempDir(), "missing.png")); err == nil {
		t.Fatal("missing file should fail")
	}
}
