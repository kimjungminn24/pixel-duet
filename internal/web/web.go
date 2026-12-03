package web

import (
	"bufio"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

//go:embed static
var webFiles embed.FS

const cmdTimeout = 10 * time.Second

const saveBodyMax = 8192

// cmdBodyMax: the page splits long strokes to stay under it.
const cmdBodyMax = 4096

func init() {
	// ES modules need a JavaScript type; the Windows registry can say text/plain for .js.
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
}

func Run(addr, httpAddr, sprites string) error {
	log.Printf("browser viewer on http://%s (canvas server %s)", httpAddr, addr)
	return http.ListenAndServe(httpAddr, Handler(addr, sprites))
}

func Handler(addr, sprites string) http.Handler {
	pages, err := fs.Sub(webFiles, "static")
	if err != nil {
		panic(err)
	}
	hub := &hubConn{addr: addr}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		serveEvents(w, r, addr)
	})
	mux.HandleFunc("GET /snapshot", func(w http.ResponseWriter, r *http.Request) {
		serveSnapshot(w, hub)
	})
	mux.HandleFunc("GET /frames", func(w http.ResponseWriter, r *http.Request) {
		serveFrames(w, hub)
	})
	mux.HandleFunc("GET /export.gif", func(w http.ResponseWriter, r *http.Request) {
		serveExport(w, hub, "image/gif", func(frames []*canvas.Canvas, pal []canvas.RGB, film proto.Film) ([]byte, error) {
			return canvas.RenderGIF(frames, pal, exportScale(frames[0]), film.FPS)
		})
	})
	mux.HandleFunc("GET /sheet.png", func(w http.ResponseWriter, r *http.Request) {
		serveExport(w, hub, "image/png", func(frames []*canvas.Canvas, pal []canvas.RGB, film proto.Film) ([]byte, error) {
			return canvas.RenderSheet(frames, pal, 1), nil
		})
	})
	mux.HandleFunc("POST /cmd", func(w http.ResponseWriter, r *http.Request) {
		serveCmd(w, r, hub)
	})
	mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
		serveSave(w, r, hub, sprites)
	})
	mux.HandleFunc("GET /gallery", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, canvas.AbsPath(sprites))
	})
	return http.NewCrossOriginProtection().Handler(mux)
}

type (
	stateEvent struct {
		Type   string `json:"type"`
		W      int    `json:"w"`
		H      int    `json:"h"`
		Paused bool   `json:"paused"`
		Grid   string `json:"grid"`
	}
	patchEvent struct {
		Type string     `json:"type"`
		Runs []patchRun `json:"runs"`
	}
	patchRun struct {
		X     int    `json:"x"`
		Y     int    `json:"y"`
		Cells string `json:"cells"` // digits, rightward from x,y
	}
	logEvent struct {
		Type    string       `json:"type"`
		Entries []logMessage `json:"entries"`
	}
	logMessage struct {
		Who  string `json:"who"`
		Text string `json:"text"`
	}
	paletteEvent struct {
		Type   string   `json:"type"`
		Colors []string `json:"colors"` // "#rrggbb" per slot; slot 0 empty
	}
	framesEvent struct {
		Type    string `json:"type"`
		Count   int    `json:"count"`
		Current int    `json:"current"` // from 1
		FPS     int    `json:"fps"`
	}
	speedEvent struct {
		Type string `json:"type"`
		MS   int64  `json:"ms"`
	}
)

func eventOf(m proto.Message) any {
	switch m.Kind {
	case proto.MsgState:
		return stateEvent{"state", m.Canvas.W, m.Canvas.H, m.Paused, m.Canvas.String()}
	case proto.MsgPatch:
		runs := make([]patchRun, len(m.Runs))
		for i, r := range m.Runs {
			runs[i] = patchRun{r.X, r.Y, r.Digits()}
		}
		return patchEvent{"patch", runs}
	case proto.MsgFrames:
		return framesEvent{"frames", m.Film.Count, m.Film.Current, m.Film.FPS}
	case proto.MsgLog:
		entries := make([]logMessage, len(m.Entries))
		for i, e := range m.Entries {
			entries[i] = logMessage{e.Who, e.Text}
		}
		return logEvent{"log", entries}
	case proto.MsgPalette:
		colors := make([]string, len(m.Palette))
		for i := 1; i < len(m.Palette); i++ {
			colors[i] = "#" + m.Palette[i].Hex()
		}
		return paletteEvent{"palette", colors}
	case proto.MsgSpeed:
		return speedEvent{"speed", m.Delay.Milliseconds()}
	}
	return nil
}

// serveEvents holds one SSE stream, backed by one hub connection, per tab.
func serveEvents(w http.ResponseWriter, r *http.Request, addr string) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer conn.Close()
	fmt.Fprintf(conn, "hello view\n")
	go func() { <-r.Context().Done(); conn.Close() }()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	br := bufio.NewReader(conn)
	for {
		m, err := proto.ReadMessage(br)
		if err != nil {
			return
		}
		ev := eventOf(m)
		if ev == nil {
			continue
		}
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
		fl.Flush()
	}
}

func serveSnapshot(w http.ResponseWriter, hub *hubConn) {
	c, paused, err := hub.state()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		W      int    `json:"w"`
		H      int    `json:"h"`
		Paused bool   `json:"paused"`
		Grid   string `json:"grid"`
	}{c.W, c.H, paused, c.String()})
}

// serveFrames sends every frame, for the timeline, onion skin and playback.
func serveFrames(w http.ResponseWriter, hub *hubConn) {
	frames, film, err := hub.reel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	grids := make([]string, len(frames))
	for i, c := range frames {
		grids[i] = c.String()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		W       int      `json:"w"`
		H       int      `json:"h"`
		Current int      `json:"current"`
		FPS     int      `json:"fps"`
		Frames  []string `json:"frames"`
	}{frames[0].W, frames[0].H, film.Current, film.FPS, grids})
}

// exportScale keeps a GIF near 256px a side, big enough to see and small enough to share.
func exportScale(c *canvas.Canvas) int {
	return max(1, 256/max(c.W, c.H))
}

func serveExport(w http.ResponseWriter, hub *hubConn, mediaType string,
	render func([]*canvas.Canvas, []canvas.RGB, proto.Film) ([]byte, error)) {
	frames, film, err := hub.reel()
	var pal []canvas.RGB
	if err == nil {
		pal, err = hub.palette()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	data, err := render(frames, pal, film)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

type saveRequest struct {
	Name   string `json:"name"`
	Folder string `json:"folder"` // empty for the server's gallery
}

// readSaveRequest accepts JSON, or a plain-text body holding only the name.
func readSaveRequest(r *http.Request, body []byte) (saveRequest, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return saveRequest{Name: strings.TrimSpace(string(body))}, nil
	}
	var req saveRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, fmt.Errorf("invalid save request")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Folder = strings.TrimSpace(req.Folder)
	return req, nil
}

func serveSave(w http.ResponseWriter, r *http.Request, hub *hubConn, sprites string) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, saveBodyMax))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req, err := readSaveRequest(r, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Folder != "" {
		sprites = req.Folder
	}
	if _, err := canvas.SpritePath(sprites, req.Name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	frames, _, err := hub.reel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	path, err := canvas.SaveFrames(sprites, req.Name, frames)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c := frames[0]
	if len(frames) > 1 {
		fmt.Fprintf(w, "%dx%d, %d frames saved to %s", c.W, c.H, len(frames), path)
		return
	}
	fmt.Fprintf(w, "%dx%d saved to %s", c.W, c.H, path)
}

// serveCmd forwards one line as a view client.
func serveCmd(w http.ResponseWriter, r *http.Request, hub *hubConn) {
	body, err := io.ReadAll(io.LimitReader(r.Body, cmdBodyMax))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	line := strings.TrimSpace(string(body))
	if line == "" {
		http.Error(w, "empty command", http.StatusBadRequest)
		return
	}
	// A second line would leave a second reply on the shared connection.
	if strings.ContainsAny(line, "\r\n") {
		http.Error(w, "one command per request", http.StatusBadRequest)
		return
	}
	res, err := hub.cmd(line)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	io.WriteString(w, res)
}
