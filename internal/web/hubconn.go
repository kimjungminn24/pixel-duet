package web

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/kimjungminn24/pixel-duet/internal/canvas"
	"github.com/kimjungminn24/pixel-duet/internal/proto"
)

// hubConn is the one hub connection every command, snapshot and save shares.
// It is a quiet view client: never held by a pause, and sent nothing it did not ask for.
type hubConn struct {
	mu   sync.Mutex
	addr string
	conn net.Conn
	r    *bufio.Reader
}

func (d *hubConn) dial() error {
	conn, err := net.DialTimeout("tcp", d.addr, cmdTimeout)
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(cmdTimeout))
	r := bufio.NewReader(conn)
	fmt.Fprintf(conn, "hello view quiet\n")
	if _, err := proto.AwaitResult(r); err != nil {
		conn.Close()
		return err
	}
	d.conn, d.r = conn, r
	return nil
}

// do runs one exchange. A kept connection that turns out dead is replaced once;
// a timeout is not retried, since the hub may still be working on the command.
func (d *hubConn) do(exchange func() error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for {
		kept := d.conn != nil
		if !kept {
			if err := d.dial(); err != nil {
				return err
			}
		}
		d.conn.SetDeadline(time.Now().Add(cmdTimeout))
		err := exchange()
		if err == nil {
			return nil
		}
		d.conn.Close()
		d.conn = nil
		var timeout net.Error
		if !kept || (errors.As(err, &timeout) && timeout.Timeout()) {
			return err
		}
	}
}

func (d *hubConn) cmd(line string) (res string, err error) {
	err = d.do(func() error {
		if _, err := fmt.Fprintf(d.conn, "%s\n", line); err != nil {
			return err
		}
		res, err = proto.AwaitResult(d.r)
		return err
	})
	return res, err
}

func (d *hubConn) reel() (frames []*canvas.Canvas, film proto.Film, err error) {
	err = d.do(func() error {
		if _, err := fmt.Fprintf(d.conn, "reel\n"); err != nil {
			return err
		}
		frames, film, err = proto.AwaitReel(d.r)
		return err
	})
	return frames, film, err
}

// palette returns the live colors, which precede the state a get is answered with.
func (d *hubConn) palette() (pal []canvas.RGB, err error) {
	err = d.do(func() error {
		if _, err := fmt.Fprintf(d.conn, "get\n"); err != nil {
			return err
		}
		for {
			m, err := proto.ReadMessage(d.r)
			if err != nil {
				return err
			}
			if m.Kind == proto.MsgPalette {
				pal = m.Palette
				return nil
			}
		}
	})
	return pal, err
}

func (d *hubConn) state() (c *canvas.Canvas, paused bool, err error) {
	err = d.do(func() error {
		if _, err := fmt.Fprintf(d.conn, "get\n"); err != nil {
			return err
		}
		c, paused, err = proto.AwaitState(d.r)
		return err
	})
	return c, paused, err
}
