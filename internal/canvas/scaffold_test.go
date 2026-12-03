package canvas

import "testing"

func paintScaffold(t *testing.T, size int, heads float64, facing string) (*Canvas, []Part) {
	t.Helper()
	parts, strokes, err := FigureScaffold(size, size, heads, facing)
	if err != nil {
		t.Fatalf("scaffold %d %g %s: %v", size, heads, facing, err)
	}
	c := NewCanvas(size, size)
	for _, s := range strokes {
		for _, p := range s.Pts {
			if !c.in(p[0], p[1]) {
				t.Fatalf("scaffold %d %g %s paints (%d,%d), off the canvas", size, heads, facing, p[0], p[1])
			}
			c.Set(p[0], p[1], s.Color)
		}
	}
	return c, parts
}

func part(t *testing.T, parts []Part, name string) Box {
	t.Helper()
	for _, p := range parts {
		if p.Name == name {
			return p.Box
		}
	}
	t.Fatalf("no %s among %+v", name, parts)
	return Box{}
}

func TestFrontScaffoldIsSymmetricAtEverySizeAndRatio(t *testing.T) {
	for _, size := range []int{16, 32, 64, 128} {
		for _, heads := range []float64{1, 2, 2.5, 3, 4, 6, 8} {
			c, _ := paintScaffold(t, size, heads, "front")
			if n, box := Asymmetry(c); n != 0 {
				t.Errorf("%d canvas, %g heads: %d pixels off the mirror inside %s", size, heads, n, box)
			}
		}
	}
}

func TestScaffoldMatchesTheChibiExampleInTheRules(t *testing.T) {
	_, parts := paintScaffold(t, 64, 2, "front")
	head := part(t, parts, "head")
	if w, h := head.X1-head.X0+1, head.Y1-head.Y0+1; w != 22 || h != 24 {
		t.Fatalf("head is %dx%d, want 22x24", w, h)
	}
	torso, leg := part(t, parts, "torso"), part(t, parts, "left leg")
	if total := leg.Y1 - head.Y0 + 1; total != 48 || torso.Y0 != head.Y1+1 || leg.Y0 != torso.Y1+1 {
		t.Fatalf("figure is %d tall with head %s torso %s leg %s, want 48 with no gaps", total, head, torso, leg)
	}
}

func TestMoreHeadsMeansASmallerHeadAndLongerLegs(t *testing.T) {
	_, chibi := paintScaffold(t, 64, 2, "front")
	_, hero := paintScaffold(t, 64, 4, "front")
	height := func(b Box) int { return b.Y1 - b.Y0 + 1 }
	if height(part(t, hero, "head")) >= height(part(t, chibi, "head")) {
		t.Fatal("a four head figure should have a smaller head than a two head one")
	}
	if height(part(t, hero, "left leg")) <= height(part(t, chibi, "left leg")) {
		t.Fatal("a four head figure should have longer legs than a two head one")
	}
}

func TestTurnedScaffoldsMirrorEachOther(t *testing.T) {
	for _, pair := range [][2]string{{"left", "right"}, {"front-left", "front-right"}, {"back-left", "back-right"}} {
		a, _ := paintScaffold(t, 64, 3, pair[0])
		b, _ := paintScaffold(t, 64, 3, pair[1])
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				if a.At(x, y) != b.At(63-x, y) {
					t.Fatalf("%s and %s differ at (%d,%d) after mirroring", pair[0], pair[1], x, y)
				}
			}
		}
		if n, _ := Asymmetry(a); n == 0 {
			t.Fatalf("%s reads the same as facing front", pair[0])
		}
	}
}

func TestScaffoldRejectsWhatItCannotDraw(t *testing.T) {
	if _, _, err := FigureScaffold(64, 64, 0, "front"); err == nil {
		t.Fatal("zero heads was accepted")
	}
	if _, _, err := FigureScaffold(64, 64, 3, "up"); err == nil {
		t.Fatal("an unknown facing was accepted")
	}
}
