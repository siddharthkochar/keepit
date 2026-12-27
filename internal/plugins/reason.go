package plugins

import (
	"strings"

	"keepit/internal/guard"
)

// The messages shown to the user. Each rule lists what the tools print.
var reasons = []struct {
	signs     []string
	message   string
	permanent bool
}{
	{[]string{guard.Refused}, "This address is on a private network, so KeepIt does not fetch it.", true},
	{[]string{"account is suspended", "suspended account", "has been suspended", "UserUnavailable"}, "The account is suspended.", true},
	{[]string{"Sign in to confirm", "login required", "log in", "logged in", "login page", "Login required", "authentication", "AuthRequired", "--cookies", "account credentials"}, "This site asks for a login, so it could not be saved.", true},
	{[]string{"Private video", "private video", "is private", "protected tweet", "Protected Tweet"}, "It is private.", true},
	{[]string{"Video unavailable", "no longer available", "has been removed", "does not exist", "HTTP Error 404", "HTTP Error 410", "NotFoundError", "Tweet unavailable", "Tweet is unavailable"}, "It is not available any more.", true},
	{[]string{"not available in your country", "geo restrict", "geo-restrict"}, "The site does not offer it in this country.", true},
	{[]string{"Requested format is not available"}, "The site offers no video format this app can play.", true},
	{[]string{"HTTP Error 429", "429 Too Many", "rate limit", "Rate limit"}, "The site asked us to slow down. Try again later.", false},
	{[]string{"HTTP Error 403", "403 Forbidden"}, "The site refused the download.", false},
	{[]string{"Name or service not known", "no such host", "Name does not resolve", "Temporary failure in name resolution", "getaddrinfo failed"}, "The site's address could not be found.", false},
	{[]string{"timed out", "Timeout", "deadline exceeded"}, "The site took too long to answer.", false},
	{[]string{"certificate", "tls:", "SSL"}, "The secure connection to the site failed.", false},
	{[]string{"No space left on device"}, "The server's disk is full.", false},
}

// Reason turns a tool's error output into plain English.
func Reason(output string) (message string, permanent bool) {
	for _, r := range reasons {
		for _, sign := range r.signs {
			if strings.Contains(output, sign) {
				return r.message, r.permanent
			}
		}
	}
	return "The download failed.", false
}
