package storage

import (
	"mime"
	"net/http"
	"path"
	"strings"
)

// Types a browser may open directly. Anything else is downloaded, so an upload
// can never run as a page on our origin. Do not add HTML, SVG or XML.
var inlineTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".pdf":  "application/pdf",
}

// setFileHeaders decides how a user file is rendered, by extension only:
// content is attacker-controlled, so it is never sniffed.
func setFileHeaders(h http.Header, name string) {
	contentType, inline := inlineTypes[strings.ToLower(path.Ext(name))]
	if !inline {
		contentType = "application/octet-stream"
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name})
		if disposition == "" {
			disposition = "attachment"
		}
		h.Set("Content-Disposition", disposition)
	}
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	// Chrome's PDF viewer does not run in a sandboxed document.
	if contentType != "application/pdf" {
		h.Set("Content-Security-Policy", "sandbox")
	}
}
