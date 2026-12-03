package canvas

import (
	"bytes"
	"image/gif"
	"image/png"
	"testing"
)

func twoFrames() []*Canvas {
	a, b := NewCanvas(4, 3), NewCanvas(4, 3)
	a.Set(0, 0, 5)
	b.Set(3, 2, 9)
	return []*Canvas{a, b}
}

func TestStripSetsFramesSideBySide(t *testing.T) {
	s := Strip(twoFrames())
	if s.W != 9 || s.H != 3 {
		t.Fatalf("strip is %dx%d, want two 4 wide frames and a divider", s.W, s.H)
	}
	if s.At(0, 0) != 5 || s.At(4, 1) != 1 || s.At(8, 2) != 9 {
		t.Fatalf("strip:\n%s", s)
	}
}

func TestGIFHoldsEveryFrameAtTheAskedSpeed(t *testing.T) {
	data, err := RenderGIF(twoFrames(), Palette, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Image) != 2 || g.Delay[0] != 10 || g.Image[0].Bounds().Dx() != 8 {
		t.Fatalf("%d frames, delay %v, %v", len(g.Image), g.Delay, g.Image[0].Bounds())
	}
	if _, _, _, a := g.Image[1].At(0, 0).RGBA(); a != 0 {
		t.Fatal("an empty pixel is not transparent")
	}
	if r, _, _, a := g.Image[1].At(7, 5).RGBA(); a == 0 || r>>8 != uint32(Palette[9].R) {
		t.Fatal("the painted pixel of frame 2 is missing")
	}
}

func TestSheetIsOneTransparentRow(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(RenderSheet(twoFrames(), Palette, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 3 {
		t.Fatalf("sheet is %v", b)
	}
	if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
		t.Fatal("an empty pixel is not transparent")
	}
	if _, _, _, a := img.At(7, 2).RGBA(); a == 0 {
		t.Fatal("frame 2 is not in the second cell")
	}
}
