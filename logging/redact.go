package logging

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// Third-party errors can embed whole response bodies.
const maxErrorLength = 1000

var emailPattern = regexp.MustCompile(`[^\s@"'<>(),;:=]+@[^\s@"'<>(),;:=]+`)

// RedactError renders err without the user data known error types embed: values
// in MySQL messages, file paths, URL queries, and email addresses.
func RedactError(err error) string {
	message := redactKnownErrors(err.Error(), err)
	return RedactText(message)
}

// RedactText masks email addresses and bounds the length.
func RedactText(text string) string {
	text = emailPattern.ReplaceAllString(text, "[email]")
	if len(text) > maxErrorLength {
		text = strings.ToValidUTF8(text[:maxErrorLength], "") + "...(truncated)"
	}
	return text
}

func redactKnownErrors(message string, err error) string {
	if safe, known := safeMessage(err); known {
		return strings.ReplaceAll(message, err.Error(), safe)
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() error }:
		if inner := wrapped.Unwrap(); inner != nil {
			return redactKnownErrors(message, inner)
		}
	case interface{ Unwrap() []error }:
		for _, inner := range wrapped.Unwrap() {
			message = redactKnownErrors(message, inner)
		}
	}
	return message
}

func safeMessage(err error) (string, bool) {
	switch e := err.(type) {
	case *mysql.MySQLError:
		return fmt.Sprintf("mysql error %d", e.Number), true
	case *fs.PathError:
		return e.Op + ": " + RedactError(orUnknown(e.Err)), true
	case *os.LinkError:
		return e.Op + ": " + RedactError(orUnknown(e.Err)), true
	case *url.Error:
		return e.Op + " " + urlOrigin(e.URL) + ": " + RedactError(orUnknown(e.Err)), true
	}
	return "", false
}

func orUnknown(err error) error {
	if err == nil {
		return errors.New("unknown error")
	}
	return err
}

func urlOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[url]"
	}
	return u.Scheme + "://" + u.Host
}
