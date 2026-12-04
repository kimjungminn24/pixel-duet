package canvas

import (
	"fmt"
	"math"
	"strings"
)

// Part is one block of a scaffold.
type Part struct {
	Name  string
	Box   Box
	Color uint8
}

// Scaffold greys, light to dark, so each block can be flood filled on its own.
const (
	scaffoldHead  = 23
	scaffoldTorso = 24
	scaffoldLegs  = 25
	scaffoldArms  = 26
)

const (
	MinHeads = 1
	MaxHeads = 8
)

// facingOf splits a facing into which way the figure leans (-1 left, 1 right) and how far it is turned:
// 0 square on, 1 three-quarter, 2 profile.
func facingOf(facing string) (lean, turn int, ok bool) {
	switch facing {
	case "", "front", "back":
		return 0, 0, true
	case "left":
		return -1, 2, true
	case "right":
		return 1, 2, true
	}
	depth, side, found := strings.Cut(facing, "-")
	if !found || (depth != "front" && depth != "back") {
		return 0, 0, false
	}
	switch side {
	case "left":
		return -1, 1, true
	case "right":
		return 1, 1, true
	}
	return 0, 0, false
}

// between slides from "from" at two heads toward "to", by step per extra head.
func between(heads, from, step, to float64) float64 {
	return min(max(from, to), max(min(from, to), from+(heads-2)*step))
}

// FigureScaffold blocks in a standing figure heads tall on a w by h canvas: head, torso, legs and arms
// as flat grey blocks, three quarters of the canvas high and centered on the mirror axis.
// The ratios slide from a chibi at two heads (wide head, narrow body, short legs) to a realistic
// figure at eight (narrow head, shoulders near two heads wide, legs over half the body).
func FigureScaffold(w, h int, heads float64, facing string) ([]Part, []Stroke, error) {
	if heads < MinHeads || heads > MaxHeads {
		return nil, nil, fmt.Errorf("heads must be between %d and %d, not %g", MinHeads, MaxHeads, heads)
	}
	lean, turn, ok := facingOf(facing)
	if !ok {
		return nil, nil, fmt.Errorf("facing must be front, back, left, right, front-left, front-right, "+
			"back-left or back-right, not %q", facing)
	}
	round := func(v float64) int { return int(math.Round(v)) }
	// even makes a width share the canvas's parity, so the block sits evenly about the mirror axis.
	even := func(v int) int {
		v = max(v, 1)
		if (w-v)%2 != 0 {
			v++
		}
		return v
	}

	top, total := h/8, h*3/4
	headH := max(3, round(float64(total)/heads))
	headW := even(round(float64(headH) * between(heads, 0.92, -0.04, 0.75)))
	body := max(0, total-headH)
	legH := round(float64(body) * between(heads, 0.4, 0.03, 0.58))
	torsoH := body - legH
	shoulders := even(round(float64(headW) * between(heads, 0.7, 0.2, 1.9)))
	limb := max(2, round(float64(shoulders)*0.27))
	torsoW := shoulders
	switch turn {
	case 1:
		torsoW = even(round(float64(shoulders) * 0.85))
	case 2:
		torsoW = even(round(float64(shoulders) * 0.6))
	}

	var parts []Part
	var set strokeSet
	block := func(name string, color uint8, x0, y0, bw, bh int) {
		if bw <= 0 || bh <= 0 {
			return
		}
		parts = append(parts, Part{name, Box{x0, y0, x0 + bw - 1, y0 + bh - 1}, color})
		for _, p := range RectPoints(x0, y0, x0+bw-1, y0+bh-1, true) {
			set.add(color, p[0], p[1])
		}
	}

	torsoX, torsoY := (w-torsoW)/2, top+headH
	legY := torsoY + torsoH
	if turn == 2 {
		legW := even(max(limb, round(float64(torsoW)*0.7)))
		block("leg", scaffoldLegs, (w-legW)/2, legY, legW, legH)
	} else {
		gap := 2 - w%2
		if turn == 1 {
			gap = w % 2
		}
		legW := max(1, (torsoW-gap)/2)
		block("left leg", scaffoldLegs, torsoX, legY, legW, legH)
		block("right leg", scaffoldLegs, torsoX+torsoW-legW, legY, legW, legH)
	}
	block("torso", scaffoldTorso, torsoX, torsoY, torsoW, torsoH)

	armH := round(float64(torsoH) * 0.9)
	if heads >= 3 {
		armH = torsoH + legH/5
	}
	switch {
	case body == 0:
	case turn == 2:
		block("arm", scaffoldArms, (w-even(limb))/2, torsoY, even(limb), armH)
	case turn == 1 && lean < 0:
		block("right arm", scaffoldArms, torsoX+torsoW, torsoY, limb, armH)
	case turn == 1:
		block("left arm", scaffoldArms, torsoX-limb, torsoY, limb, armH)
	default:
		block("left arm", scaffoldArms, torsoX-limb, torsoY, limb, armH)
		block("right arm", scaffoldArms, torsoX+torsoW, torsoY, limb, armH)
	}

	// A turned head leads the body by a little, which is what makes the facing read.
	shift := 0
	if turn > 0 {
		shift = lean * max(1, headW*turn/16)
	}
	headX := (w-headW)/2 + shift
	parts = append(parts, Part{"head", Box{headX, top, headX + headW - 1, top + headH - 1}, scaffoldHead})
	cx, cy := float64(headX)+float64(headW-1)/2, float64(top)+float64(headH-1)/2
	for _, p := range EllipsePoints(cx, cy, float64(headW-1)/2, float64(headH-1)/2, true) {
		set.add(scaffoldHead, p[0], p[1])
	}
	return parts, set.strokes(), nil
}
