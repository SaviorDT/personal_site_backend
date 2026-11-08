package mail

import (
	"context"
	"os"
)

// TEMPORARY: development aid to inspect real webhook payloads. It will be
// replaced by the real Inbound Email handling (fetch body, forward) and removed.
//
// The file holds personal data (email addresses), so it is owner-readable only
// and must not be committed.
type fileDumpInboundHandler struct {
	path string
}

func NewFileDumpInboundHandler(path string) InboundEmailHandler {
	return &fileDumpInboundHandler{path: path}
}

func (h *fileDumpInboundHandler) Handle(_ context.Context, event WebhookEvent) error {
	return os.WriteFile(h.path, event.Raw, 0o600)
}
