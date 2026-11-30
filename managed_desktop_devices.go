// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/si-mods/MyVNC/viewer"
)

const managedDesktopDeviceListSwitch = "--internal-desktop-device-list-v1"

// Both the GUI and headless helpers use the same native per-user settings,
// independent of the launcher/executable name or Desktop's custom root.
func remoteDataPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return savedRemoteDirectory(root, runtime.GOOS == "windows"), nil
}

func savedRemoteDirectory(root string, windows bool) string {
	canonical := filepath.Join(root, appName)
	// Match the exact order across platforms. Windows resolves names
	// case-insensitively, so pinable-remote differs, PinableRemote does not.
	legacy := []string{"MyVNC", "pinable-remote"}
	if windows {
		legacy = []string{"pinable-remote", "MyVNC"}
	}
	for _, name := range append([]string{appName}, legacy...) {
		dir := filepath.Join(root, name)
		if st, err := os.Stat(filepath.Join(dir, "config.json")); err == nil && st.Mode().IsRegular() {
			return dir
		}
	}
	return canonical
}

type desktopSavedDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
}

func savedDesktopDevices(cfg viewer.Config) []desktopSavedDevice {
	seen := map[string]bool{}
	out := make([]desktopSavedDevice, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		t, err := viewer.ParseURL(server)
		if err != nil || seen[server] {
			continue
		}
		seen[server] = true
		id := desktopRDPID(server)
		protocol := "rdp"
		if t.Scheme != viewer.SchemeRDP {
			sum := sha256.Sum256([]byte("pinable-desktop-saved-vnc\x00" + server))
			id = hex.EncodeToString(sum[:16])
			protocol = "vnc"
		}
		name := strings.TrimSpace(cfg.Computers[server].Name)
		if name == "" || len(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
			name = t.Host
		}
		if name == "" || len(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
			continue
		}
		out = append(out, desktopSavedDevice{ID: id, Name: name, Protocol: protocol})
		if len(out) == 32 {
			break
		}
	}
	return out
}

func runManagedDesktopDeviceList(args []string) int {
	if len(args) != 1 || !inheritedPipe(os.Stdout) {
		return 2
	}
	dir, err := remoteDataPath()
	if err != nil {
		return 1
	}
	cfg, err := viewer.LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		return 1
	}
	if err := json.NewEncoder(os.Stdout).Encode(struct {
		Devices []desktopSavedDevice `json:"devices"`
	}{savedDesktopDevices(cfg)}); err != nil {
		return 1
	}
	return 0
}
