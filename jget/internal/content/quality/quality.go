// Package quality classifies an extraction result.
package quality

import (
	"strings"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/content"
)

// Result carries the verdict and the signals that produced it.
type Result struct {
	Class   string
	Reasons []string
}

// challengeMarkers are phrases only an anti-bot interstitial or a block page
// shows. Kept lowercase.
var challengeMarkers = []string{
	"just a moment",
	"attention required",
	"checking your browser",
	"enable javascript and cookies to continue",
	"verify you are human",
	"cf-challenge",
	"captcha-delivery",
	"px-captcha",
	"access denied",
	"request blocked",
}

// loginMarkers are phrases a sign-in wall shows.
var loginMarkers = []string{
	"sign in to continue",
	"log in to continue",
	"you must be logged in",
	"please log in",
	"please sign in",
	"create an account to view",
}

// thinChars is the delivered markdown length below which a page is thin.
const thinChars = 200

// Input is what the classifier looks at.
type Input struct {
	Status   int
	Document content.Document
	HTML     []byte
}

// Classify decides what the caller actually received, most severe verdict
// first.
func Classify(in Input) Result {
	lowerHTML := strings.ToLower(string(in.HTML))
	lowerText := strings.ToLower(in.Document.Markdown)
	for _, marker := range challengeMarkers {
		if strings.Contains(lowerHTML, marker) || strings.Contains(lowerText, marker) {
			return Result{Class: content.ClassChallenge, Reasons: []string{"challenge marker: " + marker}}
		}
	}
	if in.Status >= 400 {
		return Result{Class: content.ClassErrorPage, Reasons: []string{"http status"}}
	}
	if hasPasswordField(lowerHTML) || containsMarker(lowerText, loginMarkers) {
		return Result{Class: content.ClassLoginWall, Reasons: []string{"sign-in form or wording"}}
	}
	if len(strings.TrimSpace(in.Document.Markdown)) < thinChars {
		return Result{Class: content.ClassThin, Reasons: []string{"short body"}}
	}
	return Result{Class: content.ClassContent}
}

// containsMarker reports whether text contains any marker.
func containsMarker(text string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// hasPasswordField reports whether the page carries a password input.
func hasPasswordField(lowerHTML string) bool {
	return strings.Contains(lowerHTML, `type="password"`) || strings.Contains(lowerHTML, "type=password")
}
