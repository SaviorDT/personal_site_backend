// Package logging sets up the process-wide slog logger. Call sites use log/slog
// directly, with the request context when there is one.
// See docs/adr/0003-keep-personal-data-out-of-logs.md for what may be logged.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
)

const (
	FormatJSON = "json"
	FormatText = "text"
)

// Setup installs the default logger: errors go to stderr and everything else to
// stdout, because the container runtime derives the journald priority from the
// stream. Empty or invalid settings fall back to JSON at info level, with a warning.
func Setup(stdout, stderr io.Writer, format, level string) {
	parsedLevel, levelErr := parseLevel(level)
	parsedFormat, formatErr := parseFormat(format)

	options := &slog.HandlerOptions{AddSource: true, Level: parsedLevel, ReplaceAttr: replaceAttr}
	newHandler := func(w io.Writer) slog.Handler {
		if parsedFormat == FormatText {
			return slog.NewTextHandler(w, options)
		}
		return slog.NewJSONHandler(w, options)
	}
	slog.SetDefault(slog.New(&handler{out: newHandler(stdout), err: newHandler(stderr)}))
	// The standard log package is only used by libraries (e.g. net/http) to report problems.
	slog.SetLogLoggerLevel(slog.LevelWarn)

	for _, err := range []error{levelErr, formatErr} {
		if err != nil {
			slog.Warn("logging: invalid setting ignored", "error", err)
		}
	}
}

func parseLevel(level string) (slog.Level, error) {
	if level == "" {
		return slog.LevelInfo, nil
	}
	var parsed slog.Level
	if err := parsed.UnmarshalText([]byte(level)); err != nil {
		return slog.LevelInfo, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	return parsed, nil
}

func parseFormat(format string) (string, error) {
	switch strings.ToLower(format) {
	case "", FormatJSON:
		return FormatJSON, nil
	case FormatText:
		return FormatText, nil
	default:
		return FormatJSON, fmt.Errorf("LOG_FORMAT: unknown format %q", format)
	}
}

// handler splits records between two streams and adds the request's fields.
type handler struct {
	out slog.Handler
	err slog.Handler
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.forLevel(level).Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn {
		r.PC = 0 // source is only worth its space on problems
	}
	if request := requestFrom(ctx); request != nil {
		r = r.Clone()
		request.addTo(&r)
	}
	return h.forLevel(r.Level).Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{out: h.out.WithAttrs(attrs), err: h.err.WithAttrs(attrs)}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{out: h.out.WithGroup(name), err: h.err.WithGroup(name)}
}

func (h *handler) forLevel(level slog.Level) slog.Handler {
	if level >= slog.LevelError {
		return h.err
	}
	return h.out
}

// replaceAttr redacts every logged error, so that no call site can forget to.
func replaceAttr(_ []string, attr slog.Attr) slog.Attr {
	switch value := attr.Value.Any().(type) {
	case *slog.Source:
		if value == nil || value.File == "" {
			return slog.Attr{}
		}
		file := path.Join(path.Base(path.Dir(value.File)), path.Base(value.File))
		return slog.String(attr.Key, fmt.Sprintf("%s:%d", file, value.Line))
	case error:
		return slog.String(attr.Key, RedactError(value))
	}
	return attr
}
