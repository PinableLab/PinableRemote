package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeLogSanitizesRemoteMetadata(t *testing.T) {
	dir := t.TempDir()
	lg, closer, err := openLog(dir, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer.Close() })
	lg.With("addr", "sensitive-host").Warn("connection failed",
		"err", errors.New("sensitive-key"), "name", "sensitive-name", "path", "sensitive-path",
		"body", "sensitive-packet", "width", 1920)
	lg.Debug("rfb: security type chosen", "name", "VncAuth")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, runtimeLogName))
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	if strings.Contains(log, "sensitive-") {
		t.Fatal("private data persisted")
	}
	for _, want := range []string{`"message":"connection failed"`, `"has_error":true`, `"width":1920`, `"name":"VncAuth"`, `"message":"runtime stopped"`} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %q in recorded diagnostics", want)
		}
	}
}
