package hub

import (
	"bufio"
	"strings"
	"testing"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

// do sends one command and returns its reply.
func do(t *testing.T, r *bufio.Reader, send func(string), line string) string {
	t.Helper()
	send(line)
	return nextResult(t, r)
}

// picture asks a quiet connection for the canvas as it is now.
func picture(t *testing.T, r *bufio.Reader, send func(string)) *canvas.Canvas {
	t.Helper()
	send("get")
	c, _ := readUntil(t, r, nil, proto.MsgState)
	return c
}

func TestUndoTakesBackTheLastStrokes(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "stroke 5 1,1 2,1")
	do(t, model, send, "fill 0 0 9")
	do(t, model, send, "set 7 7 3")
	if got := do(t, model, send, "undo 2"); got != "ok changed=62" {
		t.Fatalf("undo 2 = %q, want the fill and the last pixel gone", got)
	}
	if got := picture(t, model, send).Digits(canvas.Rect{X: 0, Y: 1, W: 4, H: 1}); got != "0550\n" {
		t.Fatalf("row 1 after undo = %q, want only the first stroke", got)
	}
	do(t, model, send, "undo")
	if got := do(t, model, send, "undo"); got != "err nothing to undo" {
		t.Fatalf("undo on an untouched canvas = %q", got)
	}
}

func TestStrokeThatChangesNothingIsNotAStep(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "set 1 1 5")
	do(t, model, send, "set 1 1 5")
	do(t, model, send, "undo")
	if got := picture(t, model, send).At(1, 1); got != 0 {
		t.Fatalf("pixel after one undo = %d, want it gone", got)
	}
}

func TestDrawerCannotUndoWhatThePersonDrew(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)
	person, personSend := dial(t, addr, "hello view quiet")
	nextResult(t, person)

	do(t, model, send, "set 1 1 5")
	do(t, person, personSend, "set 2 2 7")
	if got := do(t, model, send, "undo"); !strings.HasPrefix(got, "err the person has drawn since") {
		t.Fatalf("undo over the person's stroke = %q", got)
	}
	if got := do(t, person, personSend, "undo"); got != "ok changed=1" {
		t.Fatalf("the person's own undo = %q", got)
	}
	if got := do(t, model, send, "undo"); got != "ok changed=1" {
		t.Fatalf("undo once the person's stroke is gone = %q", got)
	}
}

func TestRestoreBringsACheckpointBackAndCanBeUndone(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "set 1 1 5")
	if got := do(t, model, send, "mark silhouette"); got != "ok" {
		t.Fatalf("mark = %q", got)
	}
	do(t, model, send, "clear")
	do(t, model, send, "set 3 3 9")
	if got := do(t, model, send, "restore silhouette"); got != "ok changed=2" {
		t.Fatalf("restore = %q", got)
	}
	if c := picture(t, model, send); c.At(1, 1) != 5 || c.At(3, 3) != 0 {
		t.Fatalf("canvas after restore:\n%s", c)
	}
	do(t, model, send, "undo")
	if c := picture(t, model, send); c.At(1, 1) != 0 || c.At(3, 3) != 9 {
		t.Fatalf("canvas after undoing the restore:\n%s", c)
	}

	if got := do(t, model, send, "restore nowhere"); !strings.HasPrefix(got, "err no checkpoint") {
		t.Fatalf("restore of an unknown name = %q", got)
	}
	do(t, model, send, "size 16")
	if got := do(t, model, send, "restore silhouette"); !strings.HasPrefix(got, "err no checkpoint") {
		t.Fatalf("restore across a resize = %q, want the checkpoint gone", got)
	}
	if got := do(t, model, send, "undo"); got != "err nothing to undo" {
		t.Fatalf("undo across a resize = %q", got)
	}
}

func TestClearCountsWhatItErased(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)
	do(t, model, send, "stroke 5 1,1 2,1 3,1")
	if got := do(t, model, send, "clear"); got != "ok changed=3" {
		t.Fatalf("clear = %q", got)
	}
}
