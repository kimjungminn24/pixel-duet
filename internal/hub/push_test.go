package hub

import (
	"bufio"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

func serve(t *testing.T, size int) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go New(size, time.Second).Serve(ln)
	return ln.Addr().String()
}

// scribble paints n pixels as a person, each one a change, and returns the canvas they add up to.
func scribble(t *testing.T, addr string, size, n int) *canvas.Canvas {
	t.Helper()
	person, send := dial(t, addr, "hello view")
	nextResult(t, person)
	want := canvas.NewCanvas(size, size)
	for i := 0; i < n; i++ {
		x, y, col := i%size, i/size%size, 1+i/(size*size)%2
		send(fmt.Sprintf("set %d %d %d", x, y, col))
		nextResult(t, person)
		want.Set(x, y, uint8(col))
	}
	return want
}

// readUntil applies every canvas message to c and stops after the first message of kind.
func readUntil(t *testing.T, r *bufio.Reader, c *canvas.Canvas, kind proto.Kind) (*canvas.Canvas, proto.Message) {
	t.Helper()
	for {
		m, err := proto.ReadMessage(r)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		switch m.Kind {
		case proto.MsgState:
			c = m.Canvas
		case proto.MsgPatch:
			c.Apply(m.Runs)
		}
		if m.Kind == kind {
			return c, m
		}
	}
}

func TestStrokeIsPushedAsAPatch(t *testing.T) {
	addr := serve(t, 16)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	watcher := bufio.NewReader(conn)
	seen, _ := readUntil(t, watcher, nil, proto.MsgSpeed)

	want := scribble(t, addr, 16, 5)
	for i := 0; i < 5; i++ {
		var m proto.Message
		if seen, m = readUntil(t, watcher, seen, proto.MsgPatch); len(m.Runs) != 1 || len(m.Runs[0].Cells) != 1 {
			t.Fatalf("one pixel came as %+v, want a single one-cell run", m.Runs)
		}
	}
	if seen.String() != want.String() {
		t.Fatalf("patched canvas:\n%swant:\n%s", seen, want)
	}
}

func TestReplyReachesAClientThatStoppedReading(t *testing.T) {
	addr := serve(t, 128)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// Whole-canvas fills are pushed as full states: far more than the socket can hold unread.
	person, send := dial(t, addr, "hello view")
	nextResult(t, person)
	for i := 0; i < 1500; i++ {
		send(fmt.Sprintf("fill 0 0 %d", 1+i%2))
		nextResult(t, person)
	}

	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "set 5 5 9\n")
	r := bufio.NewReader(conn)
	seen, reply := readUntil(t, r, nil, proto.MsgReply)
	if reply.Line != "ok changed=1" {
		t.Fatalf("reply = %q", reply.Line)
	}
	// The pushes dropped on the way are made up for by one full state.
	seen, _ = readUntil(t, r, seen, proto.MsgState)
	if seen.At(5, 5) != 9 || seen.At(0, 0) != 2 || seen.At(127, 127) != 2 {
		t.Fatal("the state sent after falling behind is not the current canvas")
	}
}

func TestQuietClientGetsNoPushes(t *testing.T) {
	addr := serve(t, 8)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	fmt.Fprintf(conn, "hello quiet\n")
	readUntil(t, r, nil, proto.MsgReply)

	want := scribble(t, addr, 8, 10)

	fmt.Fprintf(conn, "set 0 0 0\n")
	want.Set(0, 0, 0)
	m, err := proto.ReadMessage(r)
	if err != nil || m.Kind != proto.MsgReply {
		t.Fatalf("first message after ten strokes by someone else = %+v, %v; want the reply", m, err)
	}
	fmt.Fprintf(conn, "get\n")
	if seen, _ := readUntil(t, r, nil, proto.MsgState); seen.String() != want.String() {
		t.Fatalf("get returned:\n%swant:\n%s", seen, want)
	}
}
