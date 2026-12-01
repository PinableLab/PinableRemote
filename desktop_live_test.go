// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"testing"

	"github.com/si-mods/MyVNC/viewer"
)

// 用户在 PinableRemote 中断开后重连，任务会话应改用新连接，而不是一直停在旧连接上。
func TestDesktopLiveFollowsReconnect(t *testing.T) {
	const server = "ard://mac"
	old, fresh := &viewer.Session{}, &viewer.Session{}
	first := &tab{target: server, sess: old}
	a := &app{tabs: []*tab{first}}
	d := &desktopLiveSession{a: a, tab: first, server: server, vnc: old}

	if !d.current() || d.vnc != old {
		t.Fatal("bound session not resolved")
	}
	// 同一标签页重连。
	first.sess = fresh
	if !d.current() || d.vnc != fresh || d.tab != first {
		t.Fatal("same-tab reconnect not followed")
	}
	// 关闭标签页后在新标签页重连。
	second := &tab{target: server, sess: old}
	a.tabs = []*tab{{target: "ard://other", sess: fresh}, second}
	if !d.current() || d.vnc != old || d.tab != second {
		t.Fatal("new-tab reconnect not followed")
	}
	// 断开且未重连。
	second.sess = nil
	if d.current() || d.vnc != nil {
		t.Fatal("disconnected session reported as current")
	}
}
