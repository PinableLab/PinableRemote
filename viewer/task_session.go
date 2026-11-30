// SPDX-License-Identifier: GPL-2.0-or-later

package viewer

import (
	"context"
	"image"
	"image/draw"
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

var taskKeys = map[string]uint32{
	"BackSpace": 0xff08, "Tab": 0xff09, "Return": 0xff0d, "Escape": 0xff1b, "Delete": 0xffff,
	"Left": 0xff51, "Up": 0xff52, "Right": 0xff53, "Down": 0xff54,
}

// TaskInput 仅排入当前 RFB 会话，不走本机键鼠。文本按一个队列项提交，避免截断按键对。
func (s *Session) TaskInput(ctx context.Context, kind string, x, y int, button, key, text string) bool {
	if !s.TaskFrameReady() || s.ptrMask != 0 {
		return false
	}
	var keys []uint32
	switch kind {
	case "click":
		if !image.Pt(x, y).In(s.Shown.Bounds()) {
			return false
		}
		var mask uint16
		switch button {
		case "left":
			mask = 1
		case "middle":
			mask = 2
		case "right":
			mask = 4
		default:
			return false
		}
		if deg := int(s.rotation.Load()); deg != 0 {
			x, y = unrotatePoint(x, y, s.w, s.h, deg)
		}
		return s.queueTaskInput(input{f: func(c *rfb.Client) error {
			if ctx.Err() != nil {
				return nil
			}
			if err := c.PointerEvent(mask, x, y); err != nil {
				return err
			}
			return c.PointerEvent(0, x, y)
		}})
	case "key":
		sym := taskKeys[key]
		if sym == 0 {
			return false
		}
		keys = append(keys, sym)
	case "text":
		for _, r := range text {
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
	default:
		return false
	}
	return s.queueTaskInput(input{f: func(c *rfb.Client) error {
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
	}})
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
