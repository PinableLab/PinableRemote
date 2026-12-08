package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"

	"github.com/PinableAgents/mlog"
	"go.uber.org/zap"
)

const runtimeLogName = "runtime-remote.log"

// openLog runs after single-instance acquisition in the GUI process. Device
// discovery helpers and other stdio protocols never open the rotating writer.
func openLog(dir string, level slog.Level) (*slog.Logger, io.Closer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	minimum := "info"
	if level <= slog.LevelDebug {
		minimum = "debug"
	}
	cfg := &mlog.ZapConfig{
		Director: dir, Format: "json", Level: minimum, SingleFile: true,
		SingleFileName: runtimeLogName, MaxSize: 10, MaxBackups: 3, RetentionDay: 14,
	}
	if err := mlog.InitialZapChecked("", 0, minimum, cfg); err != nil {
		return nil, nil, err
	}
	logger := slog.New(runtimeHandler{level: level})
	return logger, runtimeLogCloser{close: sync.OnceFunc(func() {
		logger.Info("runtime stopped")
		mlog.Close()
	})}, nil
}

type runtimeLogCloser struct{ close func() }

func (c runtimeLogCloser) Close() error { c.close(); return nil }

// Keep the typed slog API consumed by RFB, native RDP and media. At the file
// boundary allow only known, safe counters/flags and locally generated enum
// labels. Never render errors, Stringer/LogValuer values, addresses, paths,
// remote desktop names, or packet bodies; even debug uses the same policy.
type runtimeHandler struct {
	level slog.Level
	bound []zap.Field
}

func (h runtimeHandler) Enabled(_ context.Context, level slog.Level) bool { return level >= h.level }
func (h runtimeHandler) Handle(_ context.Context, r slog.Record) error {
	fields := h.bound
	r.Attrs(func(attr slog.Attr) bool {
		if f, ok := runtimeField(r.Message, attr); ok {
			if len(fields) == len(h.bound) {
				fields = append([]zap.Field(nil), fields...)
			}
			fields = append(fields, f)
		}
		return true
	})
	switch {
	case r.Level >= slog.LevelError:
		mlog.ErrorW(r.Message, fields...)
	case r.Level >= slog.LevelWarn:
		mlog.WarnW(r.Message, fields...)
	case r.Level >= slog.LevelInfo:
		mlog.InfoW(r.Message, fields...)
	default:
		mlog.DebugW(r.Message, fields...)
	}
	return nil
}

func (h runtimeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	bound := make([]zap.Field, len(h.bound), len(h.bound)+len(attrs))
	copy(bound, h.bound)
	for _, attr := range attrs {
		if f, ok := runtimeField("", attr); ok {
			bound = append(bound, f)
		}
	}
	h.bound = bound
	return h
}

// No app diagnostics currently emit groups. Keep unsupported group names
// out of persisted records rather than treating caller names as safe keys.
func (h runtimeHandler) WithGroup(_ string) slog.Handler { return h }

func runtimeField(message string, attr slog.Attr) (zap.Field, bool) {
	v := attr.Value
	switch attr.Key {
	case "width", "height", "w", "h", "count", "items", "n", "attempt", "bytes", "type", "encoding", "kbps", "channels", "frequency", "elapsed", "in", "after", "percent", "scale":
		switch v.Kind() {
		case slog.KindInt64:
			return zap.Int64(attr.Key, v.Int64()), true
		case slog.KindUint64:
			return zap.Uint64(attr.Key, v.Uint64()), true
		case slog.KindFloat64:
			return zap.Float64(attr.Key, v.Float64()), true
		case slog.KindDuration:
			return zap.Duration(attr.Key, v.Duration()), true
		}
	case "encrypted", "reconnect", "connected", "fixed", "fit", "rdp", "ard", "ready", "connecting", "input":
		if v.Kind() == slog.KindBool {
			return zap.Bool(attr.Key, v.Bool()), true
		}
	case "name":
		if (message == "rfb: security type chosen" || message == "rfb: VeNCrypt subtype chosen") && v.Kind() == slog.KindString {
			return zap.String(attr.Key, v.String()), true
		}
	case "security":
		if message == "connected" && v.Kind() == slog.KindString {
			return zap.String(attr.Key, v.String()), true
		}
	case "version", "go":
		if message == "starting" && v.Kind() == slog.KindString {
			return zap.String(attr.Key, v.String()), true
		}
	case "err", "error":
		// Preserve that an operation failed without rendering its underlying error.
		if v.Kind() == slog.KindString && v.String() != "" || v.Kind() == slog.KindAny && v.Any() != nil {
			return zap.Bool("has_error", true), true
		}
	}
	return zap.Field{}, false
}
