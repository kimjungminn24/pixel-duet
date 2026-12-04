package hub

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

// Hub owns the canvas and everything shared between clients, under one lock.
type Hub struct {
	mu       sync.Mutex
	canvas   *canvas.Canvas
	paused   bool
	resumeCh chan struct{} // closed on resume
	maxWait  time.Duration

	edits     int // pixels a view client changed during the current pause
	editBox   canvas.Box
	lastEdits int // frozen at resume for the drawer that was held
	lastBox   canvas.Box

	notes  []string
	noteCh chan struct{} // closed when a note arrives

	log []proto.LogEntry

	history []step                    // one per change, oldest first
	marks   map[string]*canvas.Canvas // named checkpoints

	palette []canvas.RGB
	delay   time.Duration // gap between drawer strokes

	clients map[*client]bool
}

const (
	minSize = 8
	maxSize = 128
)

const maxDelay = 3 * time.Second

const logMax = 60

const (
	historyMax = 200
	marksMax   = 32
)

// step is the canvas as it was before one change, and whether a person made that change.
type step struct {
	before *canvas.Canvas
	view   bool
}

var markNameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)

func New(size int, maxWait time.Duration) *Hub {
	return &Hub{
		canvas:   canvas.NewCanvas(size, size),
		resumeCh: make(chan struct{}),
		noteCh:   make(chan struct{}),
		editBox:  canvas.EmptyBox(),
		lastBox:  canvas.EmptyBox(),
		maxWait:  maxWait,
		clients:  make(map[*client]bool),
		marks:    make(map[string]*canvas.Canvas),
		palette:  append([]canvas.RGB(nil), canvas.Palette...),
	}
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	c.close()
}

func (h *Hub) clientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// broadcastLocked runs under h.mu so pushes arrive in state order; push never blocks.
func (h *Hub) broadcastLocked(msg string) {
	for c := range h.clients {
		if !c.quiet.Load() {
			c.push(msg)
		}
	}
}

// commit runs change under the lock, replies to c, then pushes. One critical section keeps
// pushes in state order, and the caller never sees the state its own command caused first.
func (h *Hub) commit(c *client, change func() (push string, err error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	push, err := change()
	if err != nil {
		c.fail(err)
		return
	}
	c.reply("ok")
	if push != "" {
		h.broadcastLocked(push)
	}
}

func (h *Hub) stateLocked() string {
	return proto.EncodeState(h.canvas, h.paused)
}

// canvasPushLocked is the shorter of a patch from before and the full state; empty when nothing changed.
func (h *Hub) canvasPushLocked(before *canvas.Canvas) string {
	runs := canvas.Diff(before, h.canvas)
	if len(runs) == 0 {
		return ""
	}
	if patch := proto.EncodePatch(runs); len(patch) < len(h.canvas.Cells) {
		return patch
	}
	return h.stateLocked()
}

// greet sends a client the full state; palette first so the state can be painted.
func (h *Hub) greet(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.send(proto.EncodePalette(h.palette))
	c.send(h.stateLocked())
	c.send(proto.EncodeLog(h.log))
	c.send(proto.EncodeSpeed(h.delay))
}

func (h *Hub) setColorLocked(i int, c canvas.RGB) error {
	if i < 1 || i >= len(h.palette) {
		return fmt.Errorf("color index %d is out of range (1-%d)", i, len(h.palette)-1)
	}
	h.palette[i] = c
	return nil
}

func (h *Hub) getDelay() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.delay
}

func (h *Hub) setPausedLocked(p bool) {
	if p == h.paused {
		return
	}
	h.paused = p
	if p {
		h.edits, h.editBox = 0, canvas.EmptyBox()
		h.resumeCh = make(chan struct{})
		return
	}
	h.lastEdits, h.lastBox = h.edits, h.editBox
	close(h.resumeCh)
}

// waitIfPaused holds a drawer until resume or maxWait, and collects queued notes either way.
func (h *Hub) waitIfPaused() (proto.Handoff, bool) {
	h.mu.Lock()
	if !h.paused {
		ho := proto.Handoff{Note: h.takeNotesLocked()}
		h.mu.Unlock()
		return ho, true
	}
	ch := h.resumeCh
	h.mu.Unlock()

	start := time.Now()
	select {
	case <-ch:
	case <-time.After(h.maxWait):
		return proto.Handoff{Waited: time.Since(start)}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return proto.Handoff{
		Waited: time.Since(start),
		Edits:  h.lastEdits,
		Box:    h.lastBox,
		Note:   h.takeNotesLocked(),
	}, true
}

func (h *Hub) addNote(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	h.mu.Lock()
	h.notes = append(h.notes, s)
	close(h.noteCh)
	h.noteCh = make(chan struct{})
	h.mu.Unlock()
	h.say("you", s)
}

func (h *Hub) takeNotesLocked() string {
	s := strings.Join(h.notes, proto.NoteSep)
	h.notes = nil
	return s
}

// awaitNote blocks until a note arrives or maxWait passes.
func (h *Hub) awaitNote() (note string, waited time.Duration) {
	h.mu.Lock()
	if len(h.notes) > 0 {
		note = h.takeNotesLocked()
		h.mu.Unlock()
		return note, 0
	}
	ch := h.noteCh
	h.mu.Unlock()

	start := time.Now()
	select {
	case <-ch:
	case <-time.After(h.maxWait):
		return "", time.Since(start)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.takeNotesLocked(), time.Since(start)
}

func (h *Hub) say(who, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.log = append(h.log, proto.LogEntry{Who: who, Text: text})
	if len(h.log) > logMax {
		h.log = h.log[len(h.log)-logMax:]
	}
	h.broadcastLocked(proto.EncodeLog(h.log))
}

// draw runs one drawing command for c, then replies and pushes what changed.
func (h *Hub) draw(c *client, fields []string, ho proto.Handoff) {
	h.mu.Lock()
	defer h.mu.Unlock()
	before := h.canvas.Clone()
	n, err := h.applyDrawLocked(fields, c.view)
	if err != nil {
		c.fail(err)
		return
	}
	c.reply(proto.OKLine(n, ho))
	push := h.canvasPushLocked(before)
	if push == "" {
		return
	}
	if fields[0] != "undo" {
		h.history = append(h.history, step{before, c.view})
		if len(h.history) > historyMax {
			h.history = h.history[len(h.history)-historyMax:]
		}
	}
	h.broadcastLocked(push)
}

// resizeLocked starts over on a blank canvas; palette, log and pause carry on.
func (h *Hub) resizeLocked(n int) {
	h.canvas = canvas.NewCanvas(n, n)
	h.history = nil
	clear(h.marks)
}

func (h *Hub) markLocked(name string) error {
	if !markNameRe.MatchString(name) {
		return fmt.Errorf("checkpoint name %q: use letters, digits, - and _ only", name)
	}
	if _, known := h.marks[name]; !known && len(h.marks) >= marksMax {
		return fmt.Errorf("there are already %d checkpoints; reuse a name", marksMax)
	}
	h.marks[name] = h.canvas.Clone()
	return nil
}

// undoLocked takes the last steps changes off the history and returns the canvas from before them.
// A drawer may only take back its own: what a person drew stays.
func (h *Hub) undoLocked(steps int, fromView bool) (*canvas.Canvas, error) {
	if len(h.history) == 0 {
		return nil, fmt.Errorf("nothing to undo")
	}
	first := len(h.history) - min(steps, len(h.history))
	if !fromView {
		for _, s := range h.history[first:] {
			if s.view {
				return nil, fmt.Errorf("the person has drawn since, and their strokes are not yours to undo")
			}
		}
	}
	prev := h.history[first].before
	h.history = h.history[:first]
	return prev, nil
}

// applyDrawLocked returns the number of changed pixels.
func (h *Hub) applyDrawLocked(fields []string, fromView bool) (int, error) {
	n, box := 0, canvas.EmptyBox()
	switch cmd, args := fields[0], fields[1:]; cmd {
	case "set":
		x, y, col, err := parseXYColor(args, "set <x> <y> <color>")
		if err != nil {
			return 0, err
		}
		if h.canvas.Set(x, y, col) {
			n = 1
			box.Add(x, y)
		}
	case "fill":
		x, y, col, err := parseXYColor(args, "fill <x> <y> <color>")
		if err != nil {
			return 0, err
		}
		n, box = h.canvas.Fill(x, y, col)
	case "stroke":
		if len(args) < 2 {
			return 0, fmt.Errorf("usage: stroke <color> <x>,<y> ...")
		}
		col, err := strconv.Atoi(args[0])
		if err != nil {
			return 0, fmt.Errorf("bad color %q", args[0])
		}
		pts, err := proto.ParsePoints(args[1:])
		if err != nil {
			return 0, err
		}
		for _, p := range pts {
			if h.canvas.Set(p[0], p[1], uint8(col)) {
				n++
				box.Add(p[0], p[1])
			}
		}
	case "clear":
		blank := canvas.NewCanvas(h.canvas.W, h.canvas.H)
		n, box = canvas.Changed(h.canvas, blank)
		h.canvas = blank
	case "undo":
		steps := 1
		if len(args) > 0 {
			var err error
			if steps, err = strconv.Atoi(args[0]); err != nil || steps < 1 || len(args) > 1 {
				return 0, fmt.Errorf("usage: undo [steps]")
			}
		}
		prev, err := h.undoLocked(steps, fromView)
		if err != nil {
			return 0, err
		}
		n, box = canvas.Changed(h.canvas, prev)
		h.canvas = prev
	case "restore":
		if len(args) != 1 {
			return 0, fmt.Errorf("usage: restore <name>")
		}
		mark, ok := h.marks[args[0]]
		if !ok {
			return 0, fmt.Errorf("no checkpoint named %q", args[0])
		}
		n, box = canvas.Changed(h.canvas, mark)
		h.canvas = mark.Clone()
	default:
		return 0, fmt.Errorf("unknown command %q", cmd)
	}

	if fromView && h.paused {
		h.edits += n
		h.editBox.Union(box)
	}
	return n, nil
}

func parseXYColor(args []string, usage string) (x, y int, color uint8, err error) {
	if len(args) != 3 {
		return 0, 0, 0, fmt.Errorf("usage: %s", usage)
	}
	var v [3]int
	for i, a := range args {
		if v[i], err = strconv.Atoi(a); err != nil {
			return 0, 0, 0, fmt.Errorf("bad number %q", a)
		}
	}
	return v[0], v[1], uint8(v[2]), nil
}
