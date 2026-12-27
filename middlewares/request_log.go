package middlewares

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"personal_site/logging"
)

const RequestIDHeader = "X-Request-ID"

// RequestLogger gives each request an ID and writes one access log entry for it.
// The entry is info even for a 5xx: the cause is logged as an error where it happens.
//
// Only the route template is logged. The real URL carries credentials (Share
// Codes, verification tokens, OAuth codes) and file names.
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		// Never taken from the client, who could forge or reuse one.
		request := &logging.Request{ID: uuid.NewString(), ClientIP: c.ClientIP()}
		ctx := logging.WithRequest(c.Request.Context(), request)
		c.Request = c.Request.WithContext(ctx)
		c.Header(RequestIDHeader, request.ID)

		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		level := slog.LevelInfo
		if request.IsRoutine() || c.Request.Method == http.MethodOptions {
			level = slog.LevelDebug
		}
		slog.LogAttrs(ctx, level, "request",
			slog.String("method", c.Request.Method),
			slog.String("route", route),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			slog.Int("response_bytes", max(c.Writer.Size(), 0)),
		)
	}
}

// Recovery answers 500 to a panic and logs it as a single entry. Unlike Gin's,
// it never logs request headers, which hold the login cookie.
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			ctx := c.Request.Context()
			if err, ok := recovered.(error); ok && isClientGone(err) {
				slog.WarnContext(ctx, "request aborted: connection lost", "error", err)
				c.Abort()
				return
			}
			slog.ErrorContext(ctx, "panic recovered",
				"error", logging.RedactText(fmt.Sprint(recovered)),
				"stack", string(debug.Stack()))
			c.AbortWithStatus(http.StatusInternalServerError)
		}()
		c.Next()
	}
}

func isClientGone(err error) bool {
	return errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, http.ErrAbortHandler)
}
