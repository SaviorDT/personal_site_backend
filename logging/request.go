package logging

import (
	"context"
	"log/slog"
)

type requestKey struct{}

// Request holds what every record of one HTTP request carries. It belongs to
// the goroutine serving the request and is not safe for concurrent use.
type Request struct {
	ID       string
	ClientIP string
	userID   uint
	routine  bool
}

func WithRequest(ctx context.Context, request *Request) context.Context {
	return context.WithValue(ctx, requestKey{}, request)
}

// SetUserID records who is making the request, once that is known.
func SetUserID(ctx context.Context, userID uint) {
	if request := requestFrom(ctx); request != nil {
		request.userID = userID
	}
}

// MarkRoutine lowers this request's access log entry to debug level. It is for
// successful requests that arrive in bulk, such as upload chunks.
func MarkRoutine(ctx context.Context) {
	if request := requestFrom(ctx); request != nil {
		request.routine = true
	}
}

// IsRoutine reports whether MarkRoutine was called for this request.
func (r *Request) IsRoutine() bool {
	return r.routine
}

func requestFrom(ctx context.Context) *Request {
	if ctx == nil {
		return nil
	}
	request, _ := ctx.Value(requestKey{}).(*Request)
	return request
}

func (r *Request) addTo(record *slog.Record) {
	record.AddAttrs(slog.String("request_id", r.ID), slog.String("client_ip", r.ClientIP))
	if r.userID != 0 && !hasAttr(record, "user_id") {
		record.AddAttrs(slog.Uint64("user_id", uint64(r.userID)))
	}
}

func hasAttr(record *slog.Record, key string) bool {
	found := false
	record.Attrs(func(attr slog.Attr) bool {
		found = attr.Key == key
		return !found
	})
	return found
}
