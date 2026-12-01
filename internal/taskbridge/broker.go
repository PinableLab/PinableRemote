// SPDX-License-Identifier: GPL-2.0-or-later

// Package taskbridge 实现 Desktop 到 PinableRemote 的单会话租约，不直接向任务暴露。
package taskbridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const Version = 1

type Binding struct {
	DeviceID   string `json:"device_id"`
	TTLSeconds int    `json:"ttl_seconds"`
	AllowInput bool   `json:"allow_input,omitempty"`
}

type Status struct {
	Connected     bool `json:"connected"`
	Authenticated bool `json:"authenticated"`
	Screenshot    bool `json:"screenshot"`
	Input         bool `json:"input"`
}

type Frame struct {
	ID     uint64 `json:"id"`
	Bytes  []byte `json:"data"`
	MIME   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Input 是一次任务输入。坐标为最近截图的像素；Count 为 0 或 1 表示单击，2 表示双击；
// DX、DY 为滚轮格数（正数向右、向下）；Modifiers 为按住的 ctrl、alt、shift、meta。
type Input struct {
	FrameID   uint64   `json:"frame_id"`
	Kind      string   `json:"kind"`
	X         int      `json:"x,omitempty"`
	Y         int      `json:"y,omitempty"`
	ToX       int      `json:"to_x,omitempty"`
	ToY       int      `json:"to_y,omitempty"`
	Button    string   `json:"button,omitempty"`
	Count     int      `json:"count,omitempty"`
	DX        int      `json:"dx,omitempty"`
	DY        int      `json:"dy,omitempty"`
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	Text      string   `json:"text,omitempty"`
}

// Driver 仅访问已绑定的标签页；Close 只释放租约，不关闭用户会话。
type Driver interface {
	Status(context.Context) (Status, error)
	Screenshot(context.Context) (Frame, error)
	Input(context.Context, Input) error
	Close() error
}

// Connect uses its context only for the bounded handshake. The returned
// driver's lifetime is controlled separately by Close and operation contexts.
type Connect func(context.Context, Binding) (Driver, error)

type envelope struct {
	ID      uint64   `json:"id"`
	Op      string   `json:"op"`
	Binding *Binding `json:"binding,omitempty"`
	Input   *Input   `json:"input,omitempty"`
}

type result struct {
	ID     uint64  `json:"id"`
	OK     bool    `json:"ok"`
	Error  string  `json:"error,omitempty"`
	Status *Status `json:"status,omitempty"`
	Frame  *Frame  `json:"screenshot,omitempty"`
}

var deviceID = regexp.MustCompile("^[0-9a-f]{32}$")

const maxScroll = 10

func validModifiers(mods []string) bool {
	if len(mods) > 4 {
		return false
	}
	for n, m := range mods {
		if (m != "ctrl" && m != "alt" && m != "shift" && m != "meta") || slices.Contains(mods[:n], m) {
			return false
		}
	}
	return true
}

func validButton(b string, required bool) bool {
	return b == "left" || b == "right" || b == "middle" || (!required && b == "")
}

// validInput 只检查字段组合与取值范围；画面边界由调用方按当前截图检查。
func validInput(i Input) bool {
	point := func(x, y int) bool { return x >= 0 && x <= 4095 && y >= 0 && y <= 4095 }
	noKeys := i.Key == "" && i.Text == ""
	noTarget := i.ToX == 0 && i.ToY == 0
	noScroll := i.DX == 0 && i.DY == 0
	switch i.Kind {
	case "click":
		return point(i.X, i.Y) && validButton(i.Button, true) && i.Count >= 0 && i.Count <= 2 &&
			noKeys && noTarget && noScroll && validModifiers(i.Modifiers)
	case "move":
		return point(i.X, i.Y) && i.Button == "" && i.Count == 0 && noKeys && noTarget && noScroll && len(i.Modifiers) == 0
	case "drag":
		return point(i.X, i.Y) && point(i.ToX, i.ToY) && (i.X != i.ToX || i.Y != i.ToY) && validButton(i.Button, true) &&
			i.Count == 0 && noKeys && noScroll && validModifiers(i.Modifiers)
	case "scroll":
		return point(i.X, i.Y) && i.Button == "" && i.Count == 0 && noKeys && noTarget && !noScroll &&
			i.DX >= -maxScroll && i.DX <= maxScroll && i.DY >= -maxScroll && i.DY <= maxScroll && validModifiers(i.Modifiers)
	case "key":
		return i.X == 0 && i.Y == 0 && i.Button == "" && i.Count == 0 && i.Text == "" && noTarget && noScroll &&
			i.Key != "" && len(i.Key) <= 64 && !strings.ContainsFunc(i.Key, unicode.IsControl) && validModifiers(i.Modifiers)
	case "text":
		return i.X == 0 && i.Y == 0 && i.Button == "" && i.Count == 0 && i.Key == "" && noTarget && noScroll && len(i.Modifiers) == 0 &&
			i.Text != "" && utf8.ValidString(i.Text) && utf8.RuneCountInString(i.Text) <= 1024 && !strings.ContainsFunc(i.Text, unicode.IsControl)
	}
	return false
}

// inFrame 报告指针类输入的所有坐标都落在当前截图内。
func inFrame(i Input, width, height int) bool {
	switch i.Kind {
	case "click", "move", "scroll":
		return i.X < width && i.Y < height
	case "drag":
		return i.X < width && i.Y < height && i.ToX < width && i.ToY < height
	}
	return true
}

func checkedFrame(f Frame) bool {
	// Match dimensions against encoded JPEG/PNG headers, not untrusted metadata.
	if f.Width < 1 || f.Width > 4096 || f.Height < 1 || f.Height > 4096 || len(f.Bytes) == 0 || len(f.Bytes) > 4<<20 {
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(f.Bytes))
	return err == nil && cfg.Width == f.Width && cfg.Height == f.Height &&
		(format == "jpeg" && f.MIME == "image/jpeg" || format == "png" && f.MIME == "image/png")
}

// Serve 只接受保存设备 ID；连接关闭时撤销租约。
func Serve(parent context.Context, conn io.ReadWriteCloser, connect Connect) error {
	return serve(parent, conn, conn, connect)
}

func serve(parent context.Context, in io.ReadCloser, out io.WriteCloser, connect Connect) error {
	if connect == nil {
		return errors.New("remote session unavailable")
	}
	defer in.Close()
	defer out.Close()
	read := make(chan envelope)
	bad := make(chan bool, 1)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		defer close(read)
		defer cancel() // parent EOF also revokes in-flight handshakes and operations
		s := bufio.NewScanner(in)
		s.Buffer(make([]byte, 4096), 24<<10)
		for s.Scan() {
			line := s.Bytes()
			d := json.NewDecoder(bytes.NewReader(line))
			d.DisallowUnknownFields()
			var request envelope
			err := d.Decode(&request)
			if err == nil {
				var extra json.RawMessage
				if d.Decode(&extra) != io.EOF {
					err = errors.New("trailing data")
				}
			}
			clear(line)
			if err != nil || request.ID == 0 {
				bad <- true
				return
			}
			select {
			case read <- request:
			case <-ctx.Done():
				return
			}
		}
		if s.Err() != nil && ctx.Err() == nil {
			bad <- true
		}
	}()

	write := json.NewEncoder(out).Encode
	start := time.NewTimer(10 * time.Second)
	defer start.Stop()
	var open envelope
	select {
	case <-ctx.Done():
		return nil
	case <-start.C:
		return nil
	case r, ok := <-read:
		if !ok {
			return nil
		}
		open = r
	}
	if open.Op != "open" || open.Binding == nil || open.Input != nil || !deviceID.MatchString(open.Binding.DeviceID) || open.Binding.TTLSeconds < 1 || open.Binding.TTLSeconds > 1800 {
		return write(result{ID: open.ID, Error: "invalid_binding"})
	}
	allow := open.Binding.AllowInput
	// 租约是空闲上限：Desktop 发送 renew 时从当时起重新计满 TTL。
	ttl := time.Duration(open.Binding.TTLSeconds) * time.Second
	lease, revoke := context.WithCancel(ctx)
	defer revoke()
	expiry := time.AfterFunc(ttl, revoke)
	defer expiry.Stop()
	stopClosingPipes := context.AfterFunc(lease, func() { _ = in.Close(); _ = out.Close() })
	defer stopClosingPipes()
	handshake, stopHandshake := context.WithTimeout(lease, 110*time.Second)
	driver, err := connect(handshake, *open.Binding)
	stopHandshake()
	open.Binding = nil
	if driver != nil {
		defer driver.Close()
	}
	if lease.Err() != nil {
		return nil
	}
	if err != nil || driver == nil {
		return write(result{ID: open.ID, Error: "connect_failed"})
	}
	if err := write(result{ID: open.ID, OK: true}); err != nil {
		return err
	}

	last := open.ID
	// A frame must belong to this lease, and no click can lie outside its
	// declared bounds. Validate again after each screenshot and on disconnect.
	width, height := 0, 0
	var frameID uint64
	var frameAt time.Time
	for {
		select {
		case <-lease.Done():
			return nil
		case r, ok := <-read:
			if !ok {
				select {
				case <-bad:
					return errors.New("malformed task bridge input")
				default:
					return nil
				}
			}
			if lease.Err() != nil {
				return nil
			}
			if r.ID <= last || r.Binding != nil {
				return write(result{ID: r.ID, Error: "scope_violation"})
			}
			last = r.ID
			res := result{ID: r.ID}
			if r.Op == "disconnect" && r.Input == nil {
				res.OK = true
				return write(res)
			}
			if r.Op == "renew" && r.Input == nil {
				if !expiry.Stop() {
					return nil // 租约已到期。
				}
				expiry.Reset(ttl)
				res.OK = true
				if err := write(res); err != nil {
					return err
				}
				continue
			}
			if (r.Op != "status" && r.Op != "screenshot" && r.Op != "input") || (r.Op != "input" && r.Input != nil) {
				res.Error = "operation_unavailable"
				if err := write(res); err != nil {
					return err
				}
				continue
			}
			status, err := driver.Status(lease)
			switch {
			case err != nil:
				res.Error = "session_unavailable"
			case r.Op == "status":
				status.Input = status.Input && allow && status.Connected && status.Authenticated
				status.Screenshot = status.Screenshot && status.Connected && status.Authenticated
				if !status.Screenshot {
					width, height = 0, 0
				}
				res.OK, res.Status = true, &status
			case !status.Connected || !status.Authenticated:
				res.Error = "session_not_ready"
				width, height = 0, 0
			case r.Op == "screenshot":
				width, height = 0, 0
				if !status.Screenshot {
					res.Error = "capture_unavailable"
					break
				}
				f, e := driver.Screenshot(lease)
				if e != nil || !checkedFrame(f) {
					res.Error = "capture_failed"
					break
				}
				width, height = f.Width, f.Height
				f.ID = r.ID // unique within this broker lease
				frameID, frameAt = f.ID, time.Now()
				res.OK, res.Frame = true, &f
			case !allow:
				res.Error = "input_not_authorized"
			case !status.Input || !status.Screenshot || width == 0 || height == 0:
				res.Error = "input_unavailable"
			case r.Input == nil || r.Input.FrameID != frameID || time.Since(frameAt) > 20*time.Second:
				res.Error = "stale_frame"
			case !validInput(*r.Input) || !inFrame(*r.Input, width, height):
				res.Error = "invalid_input"
			default:
				if driver.Input(lease, *r.Input) != nil {
					res.Error = "input_failed"
				} else {
					res.OK = true
				}
				width, height = 0, 0 // 下一次输入必须基于新截图。
			}
			if lease.Err() != nil {
				return nil
			}
			if err := write(res); err != nil {
				return err
			}
		}
	}
}
