package reurl

import (
	"net/url"
	"unicode"
	"unicode/utf8"
)

const (
	maxKeyRunes       = 64
	maxTargetURLBytes = 2048
)

// validKey allows letters and digits of any script, plus "-" and "_".
func validKey(key string) bool {
	if key == "" || utf8.RuneCountInString(key) > maxKeyRunes {
		return false
	}
	for i, r := range key {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
		// Scripts like Thai need combining marks; a leading one is invisible.
		case i > 0 && unicode.IsMark(r):
		default:
			return false
		}
	}
	return true
}

// validTargetURL allows only absolute http(s) URLs, so a link can't carry script or open local apps.
func validTargetURL(raw string) bool {
	if len(raw) > maxTargetURLBytes {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}
