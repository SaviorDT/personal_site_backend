package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T, format, level string) (stdout, stderr *bytes.Buffer) {
	t.Helper()
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	Setup(stdout, stderr, format, level)
	t.Cleanup(func() { Setup(io.Discard, io.Discard, "", "") })
	return stdout, stderr
}

func decode(t *testing.T, line []byte) map[string]any {
	t.Helper()
	var entry map[string]any
	require.NoError(t, json.Unmarshal(line, &entry), "not one JSON entry: %s", line)
	return entry
}

func TestSetup(t *testing.T) {
	t.Run("only errors go to stderr", func(t *testing.T) {
		stdout, stderr := setup(t, "", "")
		slog.Warn("careful")
		slog.Error("broken")

		assert.Equal(t, "careful", decode(t, stdout.Bytes())["msg"])
		assert.Equal(t, "broken", decode(t, stderr.Bytes())["msg"])
	})

	t.Run("debug is hidden unless enabled", func(t *testing.T) {
		stdout, _ := setup(t, "", "")
		slog.Debug("detail")
		assert.Empty(t, stdout.String())

		stdout, _ = setup(t, "", "debug")
		slog.Debug("detail")
		assert.Contains(t, stdout.String(), "detail")
	})

	t.Run("text format", func(t *testing.T) {
		stdout, _ := setup(t, "text", "")
		slog.Info("hello")
		assert.Contains(t, stdout.String(), "msg=hello")
	})

	t.Run("invalid settings fall back with a warning", func(t *testing.T) {
		stdout, _ := setup(t, "xml", "loud")
		assert.Contains(t, stdout.String(), "LOG_FORMAT")
		assert.Contains(t, stdout.String(), "LOG_LEVEL")
		slog.Info("hello")
		assert.Contains(t, stdout.String(), `"msg":"hello"`)
	})

	t.Run("source is only on problems", func(t *testing.T) {
		stdout, stderr := setup(t, "", "")
		slog.Info("fine")
		slog.Error("broken")
		assert.NotContains(t, decode(t, stdout.Bytes()), "source")
		assert.Regexp(t, `^logging/logging_test\.go:\d+$`, decode(t, stderr.Bytes())["source"])
	})
}

func TestRequestFields(t *testing.T) {
	stdout, _ := setup(t, "", "")
	ctx := WithRequest(context.Background(), &Request{ID: "req-1", ClientIP: "203.0.113.9"})

	slog.InfoContext(ctx, "anonymous")
	entry := decode(t, stdout.Bytes())
	assert.Equal(t, "req-1", entry["request_id"])
	assert.Equal(t, "203.0.113.9", entry["client_ip"])
	assert.NotContains(t, entry, "user_id")

	stdout.Reset()
	SetUserID(ctx, 7)
	slog.InfoContext(ctx, "known")
	assert.EqualValues(t, 7, decode(t, stdout.Bytes())["user_id"])

	stdout.Reset()
	slog.InfoContext(ctx, "explicit", "user_id", 8)
	assert.Equal(t, 1, strings.Count(stdout.String(), "user_id"))
	assert.EqualValues(t, 8, decode(t, stdout.Bytes())["user_id"])
}

func TestRedactError(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"mysql value": {
			fmt.Errorf("insert: %w", &mysql.MySQLError{Number: 1366, Message: "Incorrect string value: 'secret'"}),
			"insert: mysql error 1366",
		},
		"file path": {
			fmt.Errorf("open upload: %w", &fs.PathError{Op: "openat", Path: "private/diary.txt", Err: fs.ErrPermission}),
			"open upload: openat: permission denied",
		},
		"rename paths": {
			&os.LinkError{Op: "renameat", Old: "diary.txt", New: "secret.txt", Err: fs.ErrExist},
			"renameat: file already exists",
		},
		"url query": {
			&url.Error{Op: "Get", URL: "https://api.example.com/x?token=abc", Err: errors.New("timeout")},
			"Get https://api.example.com: timeout",
		},
		"email": {
			errors.New("Invalid `to` field: Alice <alice@example.com>"),
			"Invalid `to` field: Alice <[email]>",
		},
		"joined errors": {
			errors.Join(errors.New("first"), &fs.PathError{Op: "open", Path: "diary.txt", Err: fs.ErrNotExist}),
			"first\nopen: file does not exist",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, RedactError(tc.err))
		})
	}

	t.Run("applies to every logged error", func(t *testing.T) {
		_, stderr := setup(t, "", "")
		slog.Error("failed", "error", errors.New("bob@example.com"))
		assert.Equal(t, "[email]", decode(t, stderr.Bytes())["error"])
	})

	t.Run("long messages are cut", func(t *testing.T) {
		assert.Less(t, len(RedactText(strings.Repeat("字", 2000))), maxErrorLength+50)
	})
}
