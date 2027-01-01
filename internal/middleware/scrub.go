package middleware

import (
	"net/http"
	"regexp"
	"strings"
)

// Matches a record id only, so backend routes such as /map/add are untouched.
var linkIDInPath = regexp.MustCompile(`(/map/|/assignments/records/)[A-Za-z0-9]{15,25}\b`)

// ScrubURL drops the query, fragment and any share link id.
func ScrubURL(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	return linkIDInPath.ReplaceAllString(raw, "${1}:id")
}

// The slash and the letters after the last dot keep module paths such as
// pocketbase@v0.43.3/apis readable.
var emailInText = regexp.MustCompile(`[^\s@<>"(),:;/=\[\]{}]+@[\p{L}\d.-]+\.\p{L}[\p{L}\d-]+`)

// ScrubEmails replaces the email addresses in a text.
func ScrubEmails(text string) string {
	return emailInText.ReplaceAllString(text, "[email]")
}

func scrubbedRequest(req *http.Request) *http.Request {
	clean := req.Clone(req.Context())
	clean.Body = http.NoBody
	clean.Header.Del("link-id")
	if referer := clean.Header.Get("Referer"); referer != "" {
		clean.Header.Set("Referer", ScrubURL(referer))
	}
	clean.URL.Path = ScrubURL(clean.URL.Path)
	clean.URL.RawPath = ""
	clean.URL.RawQuery = ""
	return clean
}
