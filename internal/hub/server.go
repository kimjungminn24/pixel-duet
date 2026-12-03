package hub

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

const DefaultAddr = "127.0.0.1:7777"

// maxQueuedPushes is how far behind a client may fall before pushes are dropped for a fresh greeting.
const maxQueuedPushes = 64

// client is one connection; all writes go through queue so one goroutine owns the socket.
type client struct {
	view  bool        // edits as a person; never held by a pause
	quiet atomic.Bool // asked for no pushes

	mu      sync.Mutex
	queue   []string
	pushes  int  // pushes waiting in queue
	lagging bool // a push was dropped, so the client is owed a full greeting
	closed  bool
	wake    chan struct{}
}

func newClient() *client { return &client{wake: make(chan struct{}, 1)} }

// send queues a message the client is waiting for; it is never dropped.
func (c *client) send(msg string) { c.enqueue(msg, false) }

// push queues a message nobody asked for. A client too far behind loses it, and every
// push after it, because a patch is only good against the state before it.
func (c *client) push(msg string) { c.enqueue(msg, true) }

func (c *client) enqueue(msg string, push bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if push {
		if c.lagging || c.pushes >= maxQueuedPushes {
			c.lagging = true
			return
		}
		c.pushes++
	}
	c.queue = append(c.queue, msg)
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// take empties the queue. caughtUp means pushes were dropped and the client has now read
// everything else, so it is time to greet it again.
func (c *client) take() (batch []string, caughtUp, closed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	batch, c.queue, c.pushes = c.queue, nil, 0
	if len(batch) == 0 && c.lagging {
		c.lagging, caughtUp = false, true
	}
	return batch, caughtUp, c.closed
}

func (c *client) reply(line string) { c.send(line + "\n") }

func (c *client) fail(err error) { c.reply("err " + err.Error()) }

func (c *client) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *client) speaker() string {
	if c.view {
		return "you"
	}
	return "claude"
}

func Run(addr string, size int, maxWait time.Duration) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	log.Printf("pixelduet server on %s, canvas %dx%d", addr, size, size)
	return New(size, maxWait).Serve(ln)
}

func (h *Hub) Serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go h.serveConn(conn)
	}
}

func (h *Hub) serveConn(conn net.Conn) {
	defer conn.Close()
	c := newClient()
	h.add(c)

	done := make(chan struct{})
	go func() {
		defer close(done)
		// A dead socket must also end the reader, or its replies would queue forever.
		defer conn.Close()
		h.write(c, conn)
	}()

	h.greet(c)
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			break
		}
		h.handle(c, strings.TrimSpace(line))
	}

	// remove closes c, which is what ends the writer goroutine.
	h.remove(c)
	<-done
}

// write drains c's queue to the socket until c closes or the socket fails.
func (h *Hub) write(c *client, conn net.Conn) {
	w := bufio.NewWriter(conn)
	for {
		batch, caughtUp, closed := c.take()
		switch {
		case caughtUp:
			h.greet(c)
		case len(batch) > 0:
			for _, msg := range batch {
				w.WriteString(msg)
			}
			if w.Flush() != nil {
				return
			}
		case closed:
			return
		default:
			<-c.wake
		}
	}
}

func (h *Hub) handle(c *client, line string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return
	}
	cmd, args := fields[0], fields[1:]
	switch cmd {
	case "hello":
		c.view = slices.Contains(args, "view")
		c.quiet.Store(slices.Contains(args, "quiet"))
		c.reply("ok")
	case "get":
		h.greet(c)
	case "say":
		h.say(c.speaker(), textAfter(line, cmd))
		c.reply("ok")
	case "note":
		h.addNote(textAfter(line, cmd))
		c.reply("ok")
	case "listen":
		note, waited := h.awaitNote()
		c.reply("ok" + proto.OKTail(proto.Handoff{Waited: waited, Note: note}))
	case "pause", "resume":
		h.commit(c, func() (string, error) {
			h.setPausedLocked(cmd == "pause")
			return h.stateLocked(), nil
		})
	case "size":
		h.commit(c, func() (string, error) {
			n, err := parseSize(args)
			if err != nil {
				return "", err
			}
			h.resizeLocked(n)
			return proto.EncodeFrames(h.filmLocked()) + h.stateLocked(), nil
		})
	case "setcolor":
		// The state follows the palette so every viewer repaints with it.
		h.commit(c, func() (string, error) {
			i, col, err := parseSetColor(args)
			if err == nil {
				err = h.setColorLocked(i, col)
			}
			return proto.EncodePalette(h.palette) + h.stateLocked(), err
		})
	case "speed":
		h.commit(c, func() (string, error) {
			d, err := parseDelay(args)
			if err != nil {
				return "", err
			}
			h.delay = max(0, min(d, maxDelay))
			return proto.EncodeSpeed(h.delay), nil
		})
	case "fps":
		h.commit(c, func() (string, error) {
			err := h.setFPSLocked(args)
			return proto.EncodeFrames(h.filmLocked()), err
		})
	case "reel":
		h.mu.Lock()
		c.send(h.reelLocked())
		h.mu.Unlock()
	case "mark":
		h.commit(c, func() (string, error) {
			if len(args) != 1 {
				return "", fmt.Errorf("usage: mark <name>")
			}
			return "", h.markLocked(args[0])
		})
	case "set", "stroke", "fill", "clear", "undo", "restore", "frame":
		h.handleDraw(c, fields)
	default:
		c.reply("err unknown command")
	}
}

func (h *Hub) handleDraw(c *client, fields []string) {
	ho := proto.Handoff{}
	if !c.view {
		var ok bool
		if ho, ok = h.waitIfPaused(); !ok {
			c.reply("paused")
			return
		}
		time.Sleep(h.getDelay())
	}
	h.draw(c, fields, ho)
}

func textAfter(line, cmd string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, cmd))
}

func parseSize(args []string) (int, error) {
	usage := fmt.Errorf("usage: size <n>, %d to %d", minSize, maxSize)
	if len(args) != 1 {
		return 0, usage
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < minSize || n > maxSize {
		return 0, usage
	}
	return n, nil
}

func parseSetColor(args []string) (int, canvas.RGB, error) {
	usage := fmt.Errorf("usage: setcolor <index> <rrggbb>")
	if len(args) != 2 {
		return 0, canvas.RGB{}, usage
	}
	i, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, canvas.RGB{}, usage
	}
	col, err := canvas.ParseHex(args[1])
	if err != nil {
		return 0, canvas.RGB{}, usage
	}
	return i, col, nil
}

func parseDelay(args []string) (time.Duration, error) {
	usage := fmt.Errorf("usage: speed <milliseconds>")
	if len(args) != 1 {
		return 0, usage
	}
	ms, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, usage
	}
	return time.Duration(ms) * time.Millisecond, nil
}
