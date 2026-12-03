package web

import (
	"bytes"
	"encoding/json"
	"image/gif"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/hub"
)

type webResponse struct {
	header http.Header
	Code   int
	Body   bytes.Buffer
}

func (r *webResponse) Header() http.Header         { return r.header }
func (r *webResponse) WriteHeader(code int)        { r.Code = code }
func (r *webResponse) Write(p []byte) (int, error) { return r.Body.Write(p) }

func TestWebSaveFolder(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go hub.New(8, time.Second).Serve(ln)
	defaultFolder := t.TempDir()
	customFolder := filepath.Join(t.TempDir(), "custom folder", "pixels")
	handler := Handler(ln.Addr().String(), defaultFolder)
	t.Run("snapshot after command", func(t *testing.T) {
		command, _ := http.NewRequest("POST", "http://localhost/cmd", strings.NewReader("set 2 3 11"))
		command.Header.Set("Origin", "http://localhost")
		written := &webResponse{header: make(http.Header), Code: 200}
		handler.ServeHTTP(written, command)
		if written.Code != 200 {
			t.Fatalf("command: %d %s", written.Code, written.Body.String())
		}
		req, _ := http.NewRequest("GET", "http://localhost/snapshot", nil)
		res := &webResponse{header: make(http.Header), Code: 200}
		handler.ServeHTTP(res, req)
		var state struct {
			W, H int
			Grid string
		}
		if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		canvas, err := canvas.ParseGrid(state.Grid)
		if res.Code != 200 || state.W != 8 || state.H != 8 || err != nil || canvas.At(2, 3) != 11 {
			t.Fatalf("stale snapshot: %d %+v %v", res.Code, state, err)
		}
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("snapshot must not be cached")
		}
	})
	for _, tc := range []struct{ name, folder, contentType, body string }{
		{"custom", customFolder, "application/json", ""},
		{"default", defaultFolder, "application/json", `{"name":"default"}`},
		{"legacy", defaultFolder, "text/plain", "legacy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body
			if body == "" {
				data, _ := json.Marshal(map[string]string{"name": tc.name, "folder": tc.folder})
				body = string(data)
			}
			req, _ := http.NewRequest("POST", "http://localhost/save", strings.NewReader(body))
			req.Header.Set("Content-Type", tc.contentType)
			req.Header.Set("Origin", "http://localhost")
			res := &webResponse{header: make(http.Header), Code: 200}
			handler.ServeHTTP(res, req)
			if res.Code != 200 {
				t.Fatalf("save: %d %s", res.Code, res.Body.String())
			}
			data, err := os.ReadFile(filepath.Join(tc.folder, tc.name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			canvas, err := canvas.ParseGrid(string(data))
			if err != nil || canvas.W != 8 || canvas.H != 8 {
				t.Fatalf("saved canvas: %v, %v", canvas, err)
			}
		})
	}
}

func TestWebRejectsInvalidSavesAndCrossOriginWrites(t *testing.T) {
	handler := Handler("127.0.0.1:0", t.TempDir())
	for _, tc := range []struct {
		path, body, origin string
		want               int
	}{
		{"/save", `{"name":"../escape"}`, "http://localhost", 400},
		{"/save", `{broken`, "http://localhost", 400},
		{"/save", strings.Repeat("x", 8193), "http://localhost", 400},
		{"/save", `{"name":"test"}`, "https://other.example", 403},
		{"/cmd", "clear", "https://other.example", 403},
		{"/cmd", "note hi\nclear", "http://localhost", 400},
	} {
		req, _ := http.NewRequest("POST", "http://localhost"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", tc.origin)
		res := &webResponse{header: make(http.Header), Code: 200}
		handler.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("%s origin %s: got %d, want %d", tc.path, tc.origin, res.Code, tc.want)
		}
	}
}

func TestAnimationIsServedSavedAndExported(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go hub.New(8, time.Second).Serve(ln)
	folder := t.TempDir()
	handler := Handler(ln.Addr().String(), folder)
	call := func(method, path, body string) *webResponse {
		req, _ := http.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://localhost")
		res := &webResponse{header: make(http.Header), Code: 200}
		handler.ServeHTTP(res, req)
		if res.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, res.Code, res.Body.String())
		}
		return res
	}
	for _, line := range []string{"set 1 1 5", "frame dup", "set 2 2 9", "fps 10"} {
		call("POST", "/cmd", line)
	}

	var film struct {
		W, H, Current, FPS int
		Frames             []string
	}
	if err := json.Unmarshal(call("GET", "/frames", "").Body.Bytes(), &film); err != nil {
		t.Fatal(err)
	}
	if len(film.Frames) != 2 || film.Current != 2 || film.FPS != 10 || film.W != 8 {
		t.Fatalf("frames = %+v", film)
	}
	second, err := canvas.ParseGrid(film.Frames[1])
	if err != nil || second.At(1, 1) != 5 || second.At(2, 2) != 9 {
		t.Fatalf("second frame = %v, %v", second, err)
	}

	exported := call("GET", "/export.gif", "")
	g, err := gif.DecodeAll(&exported.Body)
	if err != nil || len(g.Image) != 2 || g.Delay[0] != 10 {
		t.Fatalf("exported gif: %v", err)
	}
	if kind := call("GET", "/sheet.png", "").Header().Get("Content-Type"); kind != "image/png" {
		t.Fatalf("sheet is served as %q", kind)
	}

	call("POST", "/save", "walk")
	saved, err := canvas.LoadFrames(folder, "walk")
	if err != nil || len(saved) != 2 || saved[1].At(2, 2) != 9 {
		t.Fatalf("saved %d frames, %v", len(saved), err)
	}
}
