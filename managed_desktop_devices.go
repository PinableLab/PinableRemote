// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/si-mods/MyVNC/viewer"
)

// managedDesktopDeviceListSwitch 列出保存的计算机及其预先允许的任务权限。
const managedDesktopDeviceListSwitch = "--internal-desktop-device-list"

func inheritedPipe(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeNamedPipe != 0
}

const (
	remoteDataDirEnv = "PINABLE_REMOTE_DATA_DIR"
	remoteLogDirEnv  = "PINABLE_REMOTE_LOG_DIR"
)

// Both the GUI and the headless device helper use the host's explicit root.
func remoteDataPath() (string, error) {
	if dir, set, err := remoteDirectoryOverride(remoteDataDirEnv); set {
		return dir, err
	}
	if isRemoteDesktopManaged() {
		return "", errors.New("Desktop launch requires " + remoteDataDirEnv)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return savedRemoteDirectory(root, runtime.GOOS == "windows"), nil
}

func remoteLogPath(data string) (string, error) {
	if dir, set, err := remoteDirectoryOverride(remoteLogDirEnv); set {
		return dir, err
	}
	if isRemoteDesktopManaged() {
		return "", errors.New("Desktop launch requires " + remoteLogDirEnv)
	}
	return data, nil
}

func isRemoteDesktopManaged() bool {
	return desktopManaged(os.Getenv(desktopManagedEnv), os.Getenv(commonDesktopManagedEnv)) == "1"
}

func remoteDirectoryOverride(key string) (dir string, set bool, err error) {
	value, set := os.LookupEnv(key)
	if !set {
		return "", false, nil
	}
	dir = filepath.Clean(value)
	if strings.TrimSpace(value) == "" || !filepath.IsAbs(value) || dir == filepath.VolumeName(dir)+string(filepath.Separator) {
		return "", true, errors.New(key + " must designate an absolute non-root directory")
	}
	if info, statErr := os.Lstat(dir); statErr == nil && !info.IsDir() {
		return "", true, errors.New(key + " must designate a normal directory")
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return "", true, statErr
	}
	return dir, true, nil
}

// MyGo's lock is keyed by name/package, not PathUserData. Use the root-scoped
// name only for the lock; the GUI and existing native credential keys retain
// the normal app identity.
func remoteManagedInstanceName(dir string) string {
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	sum := sha256.Sum256([]byte(dir))
	return appName + " Desktop " + hex.EncodeToString(sum[:12])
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
	// TaskAccess 为空表示每次询问，view 或 input 表示已预先允许。
	TaskAccess string `json:"task_access,omitempty"`
}

func savedDesktopDevices(cfg viewer.Config) []desktopSavedDevice {
	seen := map[string]bool{}
	out := make([]desktopSavedDevice, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		device, ok := desktopDevice(server, cfg.Computers[server].Name)
		if !ok || seen[device.ID] {
			continue
		}
		switch c := cfg.Computers[server]; {
		case c.AllowsTask(true) && taskInputSupported(device.Protocol):
			device.TaskAccess = viewer.TaskAccessInput
		case c.AllowsTask(false):
			device.TaskAccess = viewer.TaskAccessView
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
	devices := savedDesktopDevices(cfg)
	if err := json.NewEncoder(os.Stdout).Encode(struct {
		Devices []desktopSavedDevice `json:"devices"`
	}{devices}); err != nil {
		return 1
	}
	return 0
}
