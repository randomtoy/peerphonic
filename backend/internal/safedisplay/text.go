// Package safedisplay filters untrusted source labels before publication.
package safedisplay

import (
	"net/url"
	"regexp"
	"strings"
)

var private = regexp.MustCompile(`(?i)://|magnet:|(?:api[_-]?key|passkey|password|token)\s*=`)

// Text drops a whole label when it includes a location or credential.
// Keep the original spelling of harmless text, including literal plus signs.
func Text(value string) string {
	value = strings.TrimSpace(value)
	if private.MatchString(value) {
		return ""
	}
	if strings.ContainsAny(value, "%+") {
		if decoded, err := url.QueryUnescape(value); err == nil && private.MatchString(decoded) {
			return ""
		}
	}
	return value
}
