// SPDX-License-Identifier: GPL-2.0-or-later

package viewer

import (
	"context"
	"image"
	"image/draw"
	"strconv"
	"unicode"

	"github.com/si-mods/MyVNC/rfb"
)

// TaskFrameReady 和 CopyTaskFrame 只由 UI 线程读取；编码使用独立副本。
func (s *Session) TaskFrameReady() bool {
	select {
	case <-s.done:
		return false
	default:
	}
	return s.Shown != nil && s.w > 0 && s.h > 0 && s.w <= 4096 && s.h <= 4096
}

func (s *Session) CopyTaskFrame() *image.RGBA {
	if !s.TaskFrameReady() {
		return nil
	}
	dst := image.NewRGBA(s.Shown.Bounds())
	draw.Draw(dst, dst.Bounds(), s.Shown, s.Shown.Bounds().Min, draw.Src)
	return dst
}

// TaskAction 是一次任务输入，字段含义同 taskbridge.Input。
type TaskAction struct {
	Kind           string
	X, Y, ToX, ToY int
	Button         string
	Count, DX, DY  int
	Key            string
	Modifiers      []string
	Text           string
}

// taskKeys 把私有协议的键名映射为 X11 keysym。
var taskKeys = func() map[string]uint32 {
	keys := map[string]uint32{
		"BackSpace": 0xff08, "Tab": 0xff09, "Return": 0xff0d, "Escape": 0xff1b, "Delete": 0xffff, "Insert": 0xff63,
		"Home": 0xff50, "End": 0xff57, "Page_Up": 0xff55, "Page_Down": 0xff56,
		"Left": 0xff51, "Up": 0xff52, "Right": 0xff53, "Down": 0xff54, "space": 0x20, "Super_L": 0xffeb,
	}
	for i := 1; i <= 12; i++ {
		keys["F"+strconv.Itoa(i)] = 0xffbe + uint32(i-1)
	}
	for c := 'a'; c <= 'z'; c++ {
		keys[string(c)] = uint32(c)
	}
	for c := '0'; c <= '9'; c++ {
		keys[string(c)] = uint32(c)
	}
	return keys
}()

var taskModifierKeys = map[string]uint32{"ctrl": 0xffe3, "alt": 0xffe9, "shift": 0xffe1, "meta": 0xffeb}

var taskButtons = map[string]uint16{"left": 1, "middle": 2, "right": 4}

// 拖动时插入的中间点数，让远端按拖动而不是瞬移处理。
const taskDragSteps = 8

// TaskInput 仅排入当前 RFB 会话，不走本机键鼠。一个动作作为一个队列项提交，避免按键对或按下/松开被拆开。
func (s *Session) TaskInput(ctx context.Context, a TaskAction) bool {
	if !s.TaskFrameReady() || s.ptrMask != 0 {
		return false
	}
	var mods []uint32
	for _, m := range a.Modifiers {
		sym, ok := taskModifierKeys[m]
		if !ok {
			return false
		}
		mods = append(mods, sym)
	}
	bounds := s.Shown.Bounds()
	deg := int(s.rotation.Load())
	point := func(x, y int) (int, int, bool) {
		if !image.Pt(x, y).In(bounds) {
			return 0, 0, false
		}
		if deg != 0 {
			x, y = unrotatePoint(x, y, s.w, s.h, deg)
		}
		return x, y, true
	}
	var steps func(c *rfb.Client) error
	switch a.Kind {
	case "click", "move", "drag", "scroll":
		x, y, ok := point(a.X, a.Y)
		if !ok {
			return false
		}
		mask := taskButtons[a.Button]
		if a.Kind != "move" && a.Kind != "scroll" && mask == 0 {
			return false
		}
		switch a.Kind {
		case "click":
			count := max(a.Count, 1)
			steps = func(c *rfb.Client) error {
				for range count {
					if err := c.PointerEvent(mask, x, y); err != nil {
						return err
					}
					if err := c.PointerEvent(0, x, y); err != nil {
						return err
					}
				}
				return nil
			}
		case "move":
			steps = func(c *rfb.Client) error { return c.PointerEvent(0, x, y) }
		case "drag":
			tx, ty, ok := point(a.ToX, a.ToY)
			if !ok {
				return false
			}
			steps = func(c *rfb.Client) error {
				if err := c.PointerEvent(0, x, y); err != nil {
					return err
				}
				if err := c.PointerEvent(mask, x, y); err != nil {
					return err
				}
				for i := 1; i <= taskDragSteps; i++ {
					if ctx.Err() != nil {
						break
					}
					if err := c.PointerEvent(mask, x+(tx-x)*i/taskDragSteps, y+(ty-y)*i/taskDragSteps); err != nil {
						return err
					}
				}
				return c.PointerEvent(0, tx, ty) // 取消时也松开按键。
			}
		case "scroll":
			type notch struct {
				mask  uint16
				count int
			}
			var notches []notch
			if a.DY != 0 {
				notches = append(notches, notch{map[bool]uint16{true: 16, false: 8}[a.DY > 0], abs(a.DY)})
			}
			if a.DX != 0 {
				notches = append(notches, notch{map[bool]uint16{true: 64, false: 32}[a.DX > 0], abs(a.DX)})
			}
			steps = func(c *rfb.Client) error {
				for _, n := range notches {
					for range n.count {
						if ctx.Err() != nil {
							return nil
						}
						if err := c.PointerEvent(n.mask, x, y); err != nil {
							return err
						}
						if err := c.PointerEvent(0, x, y); err != nil {
							return err
						}
					}
				}
				return nil
			}
		}
	case "key":
		sym := taskKeys[a.Key]
		if sym == 0 {
			return false
		}
		steps = func(c *rfb.Client) error { return tapKeys(ctx, c, []uint32{sym}) }
	case "text":
		if len(mods) > 0 {
			return false
		}
		var keys []uint32
		for _, r := range a.Text {
			if !unicode.IsPrint(r) {
				return false
			}
			sym := uint32(r)
			if sym > 0xff {
				sym |= 0x01000000
			}
			keys = append(keys, sym)
		}
		if len(keys) == 0 {
			return false
		}
		steps = func(c *rfb.Client) error { return tapKeys(ctx, c, keys) }
	default:
		return false
	}
	return s.queueTaskInput(input{f: func(c *rfb.Client) error {
		if ctx.Err() != nil {
			return nil
		}
		// 修饰键先按下、最后松开；动作失败也要松开，避免远端修饰键卡住。
		for _, sym := range mods {
			if err := c.KeyEventCode(0, sym, true); err != nil {
				return err
			}
		}
		err := steps(c)
		for i := len(mods) - 1; i >= 0; i-- {
			if upErr := c.KeyEventCode(0, mods[i], false); err == nil {
				err = upErr
			}
		}
		return err
	}})
}

func tapKeys(ctx context.Context, c *rfb.Client, keys []uint32) error {
	for _, sym := range keys {
		if ctx.Err() != nil {
			return nil
		}
		if err := c.KeyEventCode(0, sym, true); err != nil {
			return err
		}
		if err := c.KeyEventCode(0, sym, false); err != nil {
			return err
		}
	}
	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// 任务队列拥堵时拒绝任务输入，不关闭用户的 VNC 会话。
func (s *Session) queueTaskInput(in input) bool {
	s.mu.Lock()
	if len(s.queue) >= maxQueue-1 {
		s.mu.Unlock()
		return false
	}
	s.queue = append(s.queue, in)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}
