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

const managedDesktopDeviceListSwitch = "--internal-desktop-device-list-v2"

func inheritedPipe(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeNamedPipe != 0
}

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
		device, ok := desktopDevice(server, cfg.Computers[server].Name)
		if !ok || seen[device.ID] {
			continue
		}
		seen[device.ID] = true
		out = append(out, device)
	}
	return out
}

func desktopRDPID(server string) string {
	h := sha256.Sum256([]byte("pinable-desktop-rdp\x00" + server))
	return hex.EncodeToString(h[:16])
}

func desktopDevice(server, label string) (desktopSavedDevice, bool) {
	t, err := viewer.ParseURL(server)
	if err != nil {
		return desktopSavedDevice{}, false
	}
	id, protocol := desktopRDPID(server), "rdp"
	if t.Scheme != viewer.SchemeRDP {
		sum := sha256.Sum256([]byte("pinable-desktop-saved-vnc\x00" + server))
		id, protocol = hex.EncodeToString(sum[:16]), "vnc"
	}
	name := strings.TrimSpace(label)
	if name == "" || len(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		name = t.Host
	}
	if name == "" || len(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		return desktopSavedDevice{}, false
	}
	return desktopSavedDevice{ID: id, Name: name, Protocol: protocol}, true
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
