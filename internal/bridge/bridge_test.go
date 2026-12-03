package bridge

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/hub"
)

func connect(t *testing.T, size int) *bridge {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go hub.New(size, time.Second).Serve(ln)
	b := &bridge{conn: &hubConn{addr: ln.Addr().String()}, sprites: t.TempDir()}
	t.Cleanup(b.conn.drop)
	return b
}

// text takes a tool's three results and returns what it said, failing the test on an error.
func text(t *testing.T) func(*mcp.CallToolResult, any, error) string {
	return func(res *mcp.CallToolResult, _ any, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				out.WriteString(tc.Text)
			}
		}
		return out.String()
	}
}

func painted(t *testing.T, b *bridge) int {
	t.Helper()
	c, _, _, err := b.conn.canvas()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, cell := range c.Cells {
		if cell != 0 {
			n++
		}
	}
	return n
}

func TestUndoTakesBackOneToolCallHoweverManyStrokesItMade(t *testing.T) {
	b := connect(t, 32)
	ctx := context.Background()

	text(t)(b.drawRect(ctx, nil, rectArgs{Color: 11, X0: 10, Y0: 10, X1: 20, Y1: 20, Filled: true}))
	text(t)(b.drawRect(ctx, nil, rectArgs{Color: 6, X0: 12, Y0: 12, X1: 14, Y1: 14, Filled: true}))
	flat := painted(t, b)

	// Shading two colors takes two strokes, and so does ringing them in their own shades.
	text(t)(b.shade(ctx, nil, shadeArgs{}))
	text(t)(b.outline(ctx, nil, outlineArgs{}))
	if painted(t, b) == flat {
		t.Fatal("the outline added nothing")
	}
	text(t)(b.undo(ctx, nil, nil))
	if got := painted(t, b); got != flat {
		t.Fatalf("%d pixels after undoing the outline, want the %d from before it", got, flat)
	}
	text(t)(b.undo(ctx, nil, nil))
	c, _, _, _ := b.conn.canvas()
	if c.At(20, 20) != 11 || c.At(14, 14) != 6 {
		t.Fatalf("shade is still on after undo:\n%s", c)
	}
	text(t)(b.undo(ctx, nil, nil))
	text(t)(b.undo(ctx, nil, nil))
	if got := painted(t, b); got != 0 {
		t.Fatalf("%d pixels left after undoing every call", got)
	}
}

func TestScaffoldDrawsTheFigureAndSaysWhereItsBlocksAre(t *testing.T) {
	b := connect(t, 64)
	ctx := context.Background()

	if _, _, err := b.scaffold(ctx, nil, scaffoldArgs{}); err == nil {
		t.Fatal("scaffold without heads picked a ratio by itself")
	}
	got := text(t)(b.scaffold(ctx, nil, scaffoldArgs{Heads: 2}))
	for _, want := range []string{"head", "21,8-42,31", "22x24", "torso", "left leg", "right arm"} {
		if !strings.Contains(got, want) {
			t.Fatalf("reply is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "dots") {
		t.Fatalf("a 22 wide head was called too small for eyes:\n%s", got)
	}
	c, _, _, _ := b.conn.canvas()
	if n, box := canvas.Asymmetry(c); n != 0 || painted(t, b) == 0 {
		t.Fatalf("scaffold on the canvas is off the mirror by %d inside %s", n, box)
	}

	small := text(t)(b.scaffold(ctx, nil, scaffoldArgs{Heads: 4, Facing: "left"}))
	if !strings.Contains(small, "dots") {
		t.Fatalf("a four head figure on 64 should warn that eyes will be dots:\n%s", small)
	}
	text(t)(b.undo(ctx, nil, nil))
	if n, _ := canvas.Asymmetry(c); n != 0 {
		t.Fatal("undo did not take the second scaffold off")
	}
}

func TestCheckpointAndRestore(t *testing.T) {
	b := connect(t, 16)
	ctx := context.Background()

	text(t)(b.drawLine(ctx, nil, lineArgs{Color: 5, X0: 0, Y0: 0, X1: 5, Y1: 0}))
	text(t)(b.checkpoint(ctx, nil, checkpointArgs{Name: "line"}))
	text(t)(b.clearCanvas(ctx, nil, nil))
	text(t)(b.restore(ctx, nil, checkpointArgs{Name: "line"}))
	if got := painted(t, b); got != 6 {
		t.Fatalf("%d pixels after restore, want the 6 of the line", got)
	}
	if _, _, err := b.restore(ctx, nil, checkpointArgs{Name: "missing"}); err == nil {
		t.Fatal("restoring an unknown checkpoint did not fail")
	}
	if _, _, err := b.checkpoint(ctx, nil, checkpointArgs{Name: "no spaces"}); err == nil {
		t.Fatal("a checkpoint name with a space was accepted")
	}
}

func TestFramesAreAddedSelectedViewedAndSaved(t *testing.T) {
	b := connect(t, 16)
	ctx := context.Background()

	text(t)(b.drawRect(ctx, nil, rectArgs{Color: 5, X0: 2, Y0: 2, X1: 4, Y1: 4, Filled: true}))
	if got := text(t)(b.addFrame(ctx, nil, addFrameArgs{})); !strings.Contains(got, "now on frame 2 of 2") {
		t.Fatalf("add_frame said %q", got)
	}
	if got := painted(t, b); got != 9 {
		t.Fatalf("the new frame has %d pixels, want a copy of the 9 before it", got)
	}
	text(t)(b.drawPixels(ctx, nil, strokeArgs{Color: 9, Points: []point{{X: 10, Y: 10}}}))
	if got := text(t)(b.getCanvas(ctx, nil, viewArgs{})); !strings.Contains(got, "frame 2 of 2") {
		t.Fatalf("get_canvas does not say which frame it shows:\n%s", got)
	}
	if got := text(t)(b.viewFrames(ctx, nil, nil)); !strings.Contains(got, "2 frames at 8 fps") {
		t.Fatalf("view_frames said %q", got)
	}
	text(t)(b.setFPS(ctx, nil, fpsArgs{FPS: 12}))
	if _, _, err := b.setFPS(ctx, nil, fpsArgs{FPS: 0}); err == nil {
		t.Fatal("0 fps was accepted")
	}

	if got := text(t)(b.saveSprite(ctx, nil, saveSpriteArgs{Name: "hop"})); !strings.Contains(got, "2 frames") {
		t.Fatalf("save_sprite said %q", got)
	}
	saved, err := canvas.LoadFrames(b.sprites, "hop")
	if err != nil || len(saved) != 2 || saved[0].At(10, 10) != 0 || saved[1].At(10, 10) != 9 {
		t.Fatalf("saved %d frames, %v", len(saved), err)
	}
	if got := text(t)(b.listSprites(ctx, nil, nil)); !strings.Contains(got, "hop  16x16  2 frames") {
		t.Fatalf("list_sprites said %q", got)
	}

	if got := text(t)(b.selectFrame(ctx, nil, selectFrameArgs{Index: 1})); !strings.Contains(got, "now on frame 1 of 2") {
		t.Fatalf("select_frame said %q", got)
	}
	if got := text(t)(b.deleteFrame(ctx, nil, nil)); !strings.Contains(got, "now on frame 1 of 1") {
		t.Fatalf("delete_frame said %q", got)
	}
	if got := painted(t, b); got != 10 {
		t.Fatalf("%d pixels on the frame left, want the 10 of what was frame 2", got)
	}
}
