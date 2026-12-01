// Package content extracts page content into one Document shape.
package content

// Classifications reported in the envelope.
const (
	ClassContent   = "content"
	ClassThin      = "thin"
	ClassLoginWall = "login_wall"
	ClassErrorPage = "error_page"
	ClassChallenge = "challenge"
)

// Document is the extraction result. Providers, the static path and the
// browser path all produce it.
type Document struct {
	Title          string
	Byline         string
	Lang           string
	SiteName       string
	Markdown       string
	Links          []string
	Meta           map[string]string
	Provider       string
	Classification string
	Warnings       []string
	// SourceMarkup is the markup the provider converted; the guard reads it
	// instead of the response body, which may hold none of that markup.
	SourceMarkup []byte
}

// Rejected reports whether the quality gate refuses this classification.
func Rejected(classification string) bool {
	switch classification {
	case ClassThin, ClassLoginWall, ClassErrorPage, ClassChallenge:
		return true
	default:
		return false
	}
}
