// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/si-mods/MyVNC/internal/taskbridge"
	"github.com/si-mods/MyVNC/internal/win32"
	"github.com/si-mods/MyVNC/viewer"
)

const desktopLiveSwitch = "--internal-desktop-live"

var errDesktopLive = errors.New("remote session unavailable")

// desktopLiveAutoAllow 是只读查看确认框无人操作时自动允许的等待时间，须小于 Desktop 的 90 秒握手上限。
const desktopLiveAutoAllow = 30 * time.Second

type desktopLiveArgs struct{ port, token string }

func parseDesktopLive(args []string) (desktopLiveArgs, bool) {
	if len(args) != 3 || args[0] != desktopLiveSwitch {
		return desktopLiveArgs{}, false
	}
	port, err := strconv.Atoi(args[1])
	token, tokenErr := hex.DecodeString(args[2])
	if err != nil || port < 1 || port > 65535 || tokenErr != nil || len(token) != 32 {
		return desktopLiveArgs{}, false
	}
	return desktopLiveArgs{strconv.Itoa(port), args[2]}, true
}

func (a *app) serveDesktopLive(ctx context.Context, args desktopLiveArgs) {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", args.port))
	if err != nil {
		a.log.Warn("desktop live: callback", "err", err)
		return
	}
	defer c.Close()
	_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c, args.token); err != nil {
		return
	}
	_ = c.SetWriteDeadline(time.Time{})
	err = taskbridge.Serve(ctx, c, a.bindDesktopLive)
	a.log.Info("desktop live: ended", "err", err)
}

// 所有标签页访问和原生控件调用均在 UI 线程执行。
func desktopMain[T any](ctx context.Context, a *app, fn func() T) (T, error) {
	ch := make(chan T, 1)
	a.post(func() {
		if ctx.Err() == nil && !a.win.IsDestroyed() {
			ch <- fn()
		}
	})
	select {
	case value := <-ch:
		return value, ctx.Err()
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

type desktopLiveSession struct {
	a      *app
	tab    *tab
	server string
	// vnc、rdp 是最近一次解析到的会话；用户在 PinableRemote 中断开后重连时由 current 更新。
	vnc      *viewer.Session
	rdp      *win32.RDP
	input    bool
	frame    image.Rectangle
	rotation int
	// shotVNC、shotRDP 记录最近截图来自哪次连接；重连后旧帧不能用于输入。
	shotVNC *viewer.Session
	shotRDP *win32.RDP
	// logged 只用于记录就绪状态变化，避免按轮询频率刷日志。
	logged, wasReady bool
}

// bindDesktopLive 记录每个失败环节，日志只含阶段和协议，不含地址或凭据。
func (a *app) bindDesktopLive(ctx context.Context, b taskbridge.Binding) (taskbridge.Driver, error) {
	started := time.Now()
	fail := func(stage string, err error) (taskbridge.Driver, error) {
		a.log.Warn("desktop live: "+stage, "err", err, "input", b.AllowInput, "elapsed", time.Since(started).Round(time.Millisecond))
		if err == nil {
			err = errDesktopLive
		}
		return nil, err
	}
	type selection struct {
		server, name string
		tab          *tab
		vnc          *viewer.Session
		rdp          *win32.RDP
		lang         string
		// preAllowed 表示用户已在这台计算机的编辑对话框中允许此模式，无需再确认。
		preAllowed bool
	}
	sel, err := desktopMain(ctx, a, func() selection {
		for _, server := range a.cfg.Servers {
			device, ok := desktopDevice(server, a.cfg.Computers[server].Name)
			if !ok || device.ID != b.DeviceID {
				continue
			}
			if b.AllowInput && (!taskInputSupported(device.Protocol) || a.cfg.ViewOnly) {
				break
			}
			if a.win.IsMinimized() {
				a.win.Restore()
			}
			a.win.Show()
			a.win.Focus()
			s := selection{server: server, name: device.Name, lang: a.cfg.Language, preAllowed: a.cfg.Computers[server].AllowsTask(b.AllowInput)}
			for _, t := range a.tabs {
				if t.target == server {
					s.tab, s.vnc, s.rdp = t, t.sess, t.rdp
					break
				}
			}
			return s
		}
		return selection{}
	})
	// 逐次确认的输入只能升级已打开的会话；预先允许输入的计算机可直接以输入模式连接。
	if err != nil || sel.server == "" || (b.AllowInput && !sel.preAllowed && sel.vnc == nil && sel.rdp == nil) {
		return fail("device not available", err)
	}
	if sel.preAllowed {
		a.log.Info("desktop live: consent preauthorized", "input", b.AllowInput, "elapsed", time.Since(started).Round(time.Millisecond))
	} else if cerr := a.askDesktopLiveConsent(ctx, b, sel.lang, sel.name, started); cerr != nil {
		return fail(cerr.stage, cerr.err)
	}
	t, err := desktopMain(ctx, a, func() *tab {
		if !containsDesktopServer(a.cfg.Servers, sel.server) {
			return nil
		}
		if sel.tab != nil && (!a.has(sel.tab) || sel.tab.target != sel.server || (sel.vnc != nil && sel.tab.sess != sel.vnc) || (sel.rdp != nil && sel.tab.rdp != sel.rdp)) {
			return nil
		}
		t := sel.tab
		if t == nil {
			for _, existing := range a.tabs {
				if existing.target == sel.server {
					t = existing
					break
				}
			}
		}
		if t == nil {
			t = a.newTab()
			t.target, t.server = sel.server, sel.server
		}
		// Windows 上 RDP 只能截取和操作当前显示的标签页。
		if strings.HasPrefix(sel.server, "rdp://") && runtime.GOOS == "windows" {
			a.activate(t)
		}
		if t.sess == nil && t.rdp == nil && !t.connecting && !t.rc.active {
			if b.AllowInput && !sel.preAllowed {
				return nil
			}
			a.activate(t)
			a.connectTo(t, sel.server, false)
		}
		return t
	})
	if err != nil || t == nil {
		return fail("tab unavailable", err)
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		d, err := desktopMain(ctx, a, func() *desktopLiveSession {
			if !a.has(t) || t.target != sel.server || (sel.vnc != nil && t.sess != sel.vnc) || (sel.rdp != nil && t.rdp != sel.rdp) {
				return &desktopLiveSession{}
			}
			if t.sess != nil || t.rdp != nil {
				return &desktopLiveSession{a: a, tab: t, server: sel.server, vnc: t.sess, rdp: t.rdp, input: b.AllowInput}
			}
			if !t.connecting && !t.rc.active {
				return &desktopLiveSession{}
			}
			return nil
		})
		if err != nil {
			return fail("session wait", err)
		}
		if d != nil {
			if d.tab == nil {
				return fail("session ended before ready", nil)
			}
			a.log.Info("desktop live: bound", "rdp", d.rdp != nil, "elapsed", time.Since(started).Round(time.Millisecond))
			return d, nil
		}
		select {
		case <-ctx.Done():
			return fail("session wait timed out", ctx.Err())
		case <-tick.C:
		}
	}
}

func containsDesktopServer(servers []string, server string) bool {
	for _, s := range servers {
		if s == server {
			return true
		}
	}
	return false
}

// current 找到这台计算机当前的连接。授权针对设备而不是某一次连接：用户在 PinableRemote 中
// 断开后重连（同一标签页或新开标签页）时，任务继续使用新连接，不必重新绑定。
// 只在 UI 线程调用。
func (d *desktopLiveSession) current() bool {
	pick := func(t *tab) bool {
		if !d.a.has(t) || t.target != d.server || (t.sess == nil && t.rdp == nil) {
			return false
		}
		d.tab, d.vnc, d.rdp = t, t.sess, t.rdp
		return true
	}
	if d.tab != nil && pick(d.tab) {
		return true
	}
	for _, t := range d.a.tabs {
		if pick(t) {
			return true
		}
	}
	d.vnc, d.rdp = nil, nil
	return false
}

func (d *desktopLiveSession) ready() bool {
	return d.current() && ((d.vnc != nil && d.vnc.TaskFrameReady()) || (d.rdp != nil && d.rdp.TaskCaptureReady()))
}

func (d *desktopLiveSession) Status(ctx context.Context) (taskbridge.Status, error) {
	return desktopMain(ctx, d.a, func() taskbridge.Status {
		ready := d.ready()
		if !d.logged || ready != d.wasReady {
			d.logged, d.wasReady = true, ready
			connecting, errText := false, ""
			if d.tab != nil && d.a.has(d.tab) {
				connecting, errText = d.tab.connecting, d.tab.errText
			}
			d.a.log.Info("desktop live: status", "ready", ready, "rdp", d.rdp != nil, "connecting", connecting, "error", errText)
		}
		canInput := d.vnc != nil || (d.rdp != nil && taskInputSupported("rdp"))
		return taskbridge.Status{Connected: ready, Authenticated: ready, Screenshot: ready, Input: ready && d.input && canInput && !d.a.cfg.ViewOnly}
	})
}

func (d *desktopLiveSession) Screenshot(ctx context.Context) (taskbridge.Frame, error) {
	img, err := desktopMain(ctx, d.a, func() image.Image {
		d.frame, d.shotVNC, d.shotRDP = image.Rectangle{}, nil, nil
		if !d.ready() {
			return nil
		}
		if d.vnc != nil {
			src := d.vnc.CopyTaskFrame()
			if src == nil {
				return nil
			}
			d.frame, d.rotation, d.shotVNC = src.Bounds(), d.a.cfg.Orientation, d.vnc
			return src
		}
		if runtime.GOOS == "windows" && (d.a.active != d.tab || d.a.win.IsMinimized() || d.a.modal()) {
			d.a.log.Warn("desktop live: capture blocked", "active", d.a.active == d.tab, "minimized", d.a.win.IsMinimized(), "modal", d.a.modal())
			return nil
		}
		img := d.rdp.TaskCapture()
		if img == nil {
			d.a.log.Warn("desktop live: capture empty")
			return nil
		}
		d.frame, d.shotRDP = img.Bounds(), d.rdp
		return img
	})
	if err != nil || img == nil {
		return taskbridge.Frame{}, errDesktopLive
	}
	var buf bytes.Buffer
	for _, quality := range []int{80, 55, 30} {
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			break
		}
		if buf.Len() <= 2<<20 {
			return taskbridge.Frame{Bytes: buf.Bytes(), MIME: "image/jpeg", Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, nil
		}
	}
	return taskbridge.Frame{}, errDesktopLive
}

func (d *desktopLiveSession) Input(ctx context.Context, action taskbridge.Input) error {
	ok, err := desktopMain(ctx, d.a, func() bool {
		if !d.input || !d.ready() || d.a.cfg.ViewOnly || d.tab.buttons != 0 || d.a.modal() || d.frame.Empty() ||
			d.vnc != d.shotVNC || d.rdp != d.shotRDP {
			return false
		}
		if d.vnc != nil {
			if d.rotation != d.a.cfg.Orientation || d.frame != d.vnc.Shown.Bounds() {
				return false
			}
			return d.vnc.TaskInput(ctx, viewer.TaskAction{Kind: action.Kind, X: action.X, Y: action.Y, ToX: action.ToX, ToY: action.ToY,
				Button: action.Button, Count: action.Count, DX: action.DX, DY: action.DY, Key: action.Key, Modifiers: action.Modifiers, Text: action.Text})
		}
		// 与截图条件一致：标签页可见且未被遮挡；画面尺寸变化后必须重新截图。
		if !taskInputSupported("rdp") || d.a.active != d.tab || d.a.win.IsMinimized() {
			return false
		}
		if w, h := d.rdp.TaskOutputSize(); d.frame != image.Rect(0, 0, w, h) {
			return false
		}
		err := d.rdp.TaskInput(win32.TaskInput{Kind: action.Kind, X: action.X, Y: action.Y, ToX: action.ToX, ToY: action.ToY,
			Button: action.Button, Count: action.Count, DX: action.DX, DY: action.DY, Key: action.Key, Modifiers: action.Modifiers, Text: action.Text})
		d.a.log.Info("desktop live: rdp input", "kind", action.Kind, "err", err, "diag", d.rdp.TaskInputDiag())
		return err == nil
	})
	if err != nil || !ok {
		return errDesktopLive
	}
	return nil
}

// 撤销仅释放任务的通道，标签页和远程连接仍由本地用户管理。
func (*desktopLiveSession) Close() error { return nil }

// taskInputSupported 报告任务能否向该协议的会话发送键鼠：RDP 仅在 Windows 上支持。
func taskInputSupported(protocol string) bool {
	return protocol == "vnc" || (protocol == "rdp" && runtime.GOOS == "windows")
}

func desktopLiveSupported() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

type consentError struct {
	stage string
	err   error
}

// askDesktopLiveConsent 弹出本地确认框；对本进程副本的命令行请求也要求本地同意，不把启动参数视为授权。
func (a *app) askDesktopLiveConsent(ctx context.Context, b taskbridge.Binding, lang, name string, started time.Time) *consentError {
	title, message, deny, allow := "Workflow remote desktop", "Allow this task to view the selected remote session? If disconnected, PinableRemote will connect using the saved profile. Viewing is allowed automatically in 30 seconds.", "Cancel", "Allow viewing"
	if b.AllowInput {
		message, allow = "Allow this task to send keyboard and mouse input to this session?", "Allow input"
	}
	if strings.HasPrefix(lang, "zh") || (lang == "" && strings.HasPrefix(mygo.App.Locale(), "zh")) {
		title, message, deny, allow = "工作流远程桌面", "允许此任务查看所选远程会话？若设备未连接，PinableRemote 将使用已保存的配置连接。30 秒内无操作将自动允许查看。", "取消", "允许查看"
		if b.AllowInput {
			message, allow = "允许此任务向该远程会话发送键盘和鼠标输入？", "允许输入"
		}
	}
	// 对本进程副本的命令行请求也要求本地同意，不把启动参数视为授权。
	if !a.desktopLiveConsent.CompareAndSwap(false, true) {
		return &consentError{"consent already pending", nil}
	}
	chosen := make(chan bool, 1)
	go func() {
		defer a.desktopLiveConsent.Store(false)
		if ctx.Err() != nil {
			chosen <- false
			return
		}
		result, e := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageQuestion, Title: title, Message: message + "\n\n" + name, Buttons: []string{deny, allow}, DefaultButton: 0, CancelButton: 0})
		chosen <- e == nil && result.Button == 1
	}()
	// 只读查看无人操作时自动允许；键盘鼠标输入始终需要本地点击。
	var auto <-chan time.Time
	if !b.AllowInput {
		timer := time.NewTimer(desktopLiveAutoAllow)
		defer timer.Stop()
		auto = timer.C
	}
	select {
	case <-ctx.Done():
		win32.CloseOwnDialog(title)
		return &consentError{"consent timed out", ctx.Err()}
	case <-auto:
		// 收起已失效的确认框；其后续结果被忽略。
		win32.CloseOwnDialog(title)
		a.log.Info("desktop live: consent auto allowed", "elapsed", time.Since(started).Round(time.Millisecond))
	case ok := <-chosen:
		if !ok {
			return &consentError{"consent denied", nil}
		}
		a.log.Info("desktop live: consent allowed", "elapsed", time.Since(started).Round(time.Millisecond))
	}
	return nil
}
