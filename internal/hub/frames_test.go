package hub

import (
	"bufio"
	"strings"
	"testing"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

func reel(t *testing.T, r *bufio.Reader, send func(string)) ([]*canvas.Canvas, proto.Film) {
	t.Helper()
	send("reel")
	_, m := readUntil(t, r, nil, proto.MsgReel)
	return m.Frames, m.Film
}

func TestDrawingTouchesOnlyTheCurrentFrame(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "set 1 1 5")
	do(t, model, send, "frame dup")
	do(t, model, send, "set 2 2 9")
	do(t, model, send, "frame add")
	do(t, model, send, "set 3 3 7")

	frames, film := reel(t, model, send)
	if film != (proto.Film{Count: 3, Current: 3, FPS: defaultFPS}) {
		t.Fatalf("film = %+v", film)
	}
	for i, want := range []string{"1,1=5 2,2=0 3,3=0", "1,1=5 2,2=9 3,3=0", "1,1=0 2,2=0 3,3=7"} {
		c := frames[i]
		got := strings.Join([]string{
			"1,1=" + c.Digits(canvas.Rect{X: 1, Y: 1, W: 1, H: 1})[:1],
			"2,2=" + c.Digits(canvas.Rect{X: 2, Y: 2, W: 1, H: 1})[:1],
			"3,3=" + c.Digits(canvas.Rect{X: 3, Y: 3, W: 1, H: 1})[:1],
		}, " ")
		if got != want {
			t.Errorf("frame %d: %s, want %s", i+1, got, want)
		}
	}

	do(t, model, send, "frame go 1")
	if c := picture(t, model, send); c.At(1, 1) != 5 || c.At(3, 3) != 0 {
		t.Fatalf("frame 1 after going back to it:\n%s", c)
	}
}

func TestFrameSwitchReachesViewersAsTheNewPicture(t *testing.T) {
	addr := serve(t, 8)
	watcher, _ := dial(t, addr, "")
	seen, _ := readUntil(t, watcher, nil, proto.MsgSpeed)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "set 1 1 5")
	do(t, model, send, "frame add")
	var m proto.Message
	seen, m = readUntil(t, watcher, seen, proto.MsgFrames)
	if m.Film.Count != 2 || m.Film.Current != 2 || seen.At(1, 1) != 0 {
		t.Fatalf("after frame add the watcher has film %+v and canvas:\n%s", m.Film, seen)
	}
	do(t, model, send, "frame go 1")
	if seen, _ = readUntil(t, watcher, seen, proto.MsgFrames); seen.At(1, 1) != 5 {
		t.Fatalf("after going back to frame 1 the watcher has:\n%s", seen)
	}
}

func TestUndoStaysOnItsOwnFrame(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	do(t, model, send, "set 1 1 5")
	do(t, model, send, "frame dup")
	if got := do(t, model, send, "undo"); !strings.HasPrefix(got, "err the last change was on another frame") {
		t.Fatalf("undo on frame 2 of a stroke made on frame 1 = %q", got)
	}
	do(t, model, send, "set 2 2 9")
	do(t, model, send, "frame del")
	if got := do(t, model, send, "undo"); got != "ok changed=1" {
		t.Fatalf("undo on frame 1 after frame 2 and its history were deleted = %q", got)
	}
}

func TestFrameCommandsRefuseWhatTheyCannotDo(t *testing.T) {
	addr := serve(t, 8)
	model, send := dial(t, addr, "hello quiet")
	nextResult(t, model)

	for line, want := range map[string]string{
		"frame del":  "err the last frame cannot be deleted",
		"frame go 2": "err there is no frame 2",
		"frame go 0": "err there is no frame 0",
		"frame":      "err usage",
		"fps 0":      "err usage",
		"fps 99":     "err usage",
	} {
		if got := do(t, model, send, line); !strings.HasPrefix(got, want) {
			t.Errorf("%s = %q, want %q", line, got, want)
		}
	}
	if got := do(t, model, send, "fps 12"); got != "ok" {
		t.Fatalf("fps 12 = %q", got)
	}
	for i := 1; i < maxFrames; i++ {
		do(t, model, send, "frame add")
	}
	if got := do(t, model, send, "frame add"); !strings.HasPrefix(got, "err an animation holds at most") {
		t.Fatalf("frame %d was accepted: %q", maxFrames+1, got)
	}
	do(t, model, send, "size 16")
	if frames, film := reel(t, model, send); len(frames) != 1 || film.FPS != 12 || frames[0].W != 16 {
		t.Fatalf("after a resize: %d frames, %+v", len(frames), film)
	}
}
