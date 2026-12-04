// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/si-mods/MyVNC/viewer"
)

func TestDesktopRemoteManagedPaths(t *testing.T) {
	root := t.TempDir()
	data, logs := filepath.Join(root, "data", "pinable-remote"), filepath.Join(root, "logs", "pinable-remote")
	t.Setenv(remoteDataDirEnv, data)
	t.Setenv(remoteLogDirEnv, logs)
	if got, err := remoteDataPath(); err != nil || got != data {
		t.Fatalf("data=%q %v", got, err)
	}
	if got, err := remoteLogPath(data); err != nil || got != logs {
		t.Fatalf("logs=%q %v", got, err)
	}
	if remoteManagedInstanceName(data) == remoteManagedInstanceName(filepath.Join(root, "other")) {
		t.Fatal("separate roots can forward into each other")
	}
	for _, v := range []string{"", "relative", "   "} {
		t.Setenv(remoteDataDirEnv, v)
		if _, err := remoteDataPath(); err == nil {
			t.Fatalf("invalid override %q fell through", v)
		}
	}
}

func TestRemoteManagedDeviceHelperReadsTheExplicitRoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(remoteDataDirEnv, dir)
	t.Setenv("PINABLE_REMOTE_TEST_LIST_CHILD", "1")
	const address = "rdp://example.test"
	cfg := viewer.Config{Servers: []string{address}}
	if err := cfg.Save(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRemoteManagedDeviceListChild$")
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var response struct{ Devices []desktopSavedDevice }
	if err = json.Unmarshal(output, &response); err != nil || len(response.Devices) != 1 || response.Devices[0].Name != "example.test" {
		t.Fatalf("wrong device response: %s (%v)", output, err)
	}
}

func TestRemoteManagedDeviceListChild(t *testing.T) {
	if os.Getenv("PINABLE_REMOTE_TEST_LIST_CHILD") != "1" {
		return
	}
	os.Exit(runManagedDesktopDeviceList([]string{managedDesktopDeviceListSwitch}))
}

func TestDesktopRemoteRequiresExplicitDirectories(t *testing.T) {
	for _, marker := range []string{desktopManagedEnv, commonDesktopManagedEnv} {
		t.Run(marker, func(t *testing.T) {
			t.Setenv(marker, "1")
			for _, key := range []string{remoteDataDirEnv, remoteLogDirEnv} {
				t.Setenv(key, "")
				if err := os.Unsetenv(key); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := remoteDataPath(); err == nil {
				t.Fatal("marked Desktop launch reused old data defaults")
			}
			if _, err := remoteLogPath(t.TempDir()); err == nil {
				t.Fatal("marked Desktop launch reused old log defaults")
			}
		})
	}
}
