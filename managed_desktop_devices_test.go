package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/si-mods/MyVNC/viewer"
)

func TestSavedRemoteDirectoryFindsLegacyWithoutMixingProfiles(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "pinable-remote")
	canonical := filepath.Join(root, appName)
	save := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, windows := range []bool{false, true} {
		if dir := savedRemoteDirectory(root, windows); dir != canonical {
			t.Fatal(dir)
		}
	}
	save(legacy)
	for _, windows := range []bool{false, true} {
		if dir := savedRemoteDirectory(root, windows); dir != legacy {
			t.Fatal(dir)
		}
	}
	save(canonical)
	for _, windows := range []bool{false, true} {
		if dir := savedRemoteDirectory(root, windows); dir != canonical {
			t.Fatal(dir)
		}
	}
}

func TestSavedDesktopDevicesIncludesBothProtocolsWithoutAccountData(t *testing.T) {
	const rdp = "rdp://192.0.2.1"
	cfg := viewer.Config{
		Servers:   []string{rdp, "ard://mac", rdp, "ftp://bad"},
		Computers: map[string]viewer.Computer{rdp: {Name: "Saved Windows", Username: "must-not-export"}},
	}
	devices := savedDesktopDevices(cfg)
	if len(devices) != 2 || devices[0].Protocol != "rdp" || devices[0].ID != desktopRDPID(rdp) ||
		devices[1].Protocol != "vnc" {
		t.Fatalf("%+v", devices)
	}
	body, err := json.Marshal(devices)
	if err != nil || strings.Contains(string(body), "must-not-export") || strings.Contains(string(body), "192.0.2.1") {
		t.Fatalf("unexpected metadata: %s (%v)", body, err)
	}
}
