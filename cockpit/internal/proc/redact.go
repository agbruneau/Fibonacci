package proc

import "regexp"

// RedactedPlaceholder replaces masked secrets in logs and command previews (SEC-LOG-01).
const RedactedPlaceholder = "[REDACTED]"

var (
	rePrivateKeyBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reCockpitToken    = regexp.MustCompile(`(?i)(X-Cockpit-Token\s*[:=]\s*)([^\s"',;]+)`)
	reBearerToken     = regexp.MustCompile(`(?i)(Bearer\s+)([A-Za-z0-9._~+/=-]+)`)
	reGoogleOAuth     = regexp.MustCompile(`ya29\.[A-Za-z0-9._-]+`)
	reTicketParam     = regexp.MustCompile(`(?i)(ticket=)[A-Za-z0-9._-]+`)
	reGoogleRefresh   = regexp.MustCompile(`1//[A-Za-z0-9._-]+`)
)

// RedactSecrets masks X-Cockpit-Token values, Bearer tokens, Google ADC/OAuth ya29.* tokens,
// single-use ticket= parameters, Google OAuth 1//... refresh tokens, and PEM private key
// blocks with RedactedPlaceholder (SEC-LOG-01).
func RedactSecrets(s string) string {
	if s == "" {
		return ""
	}
	out := rePrivateKeyBlock.ReplaceAllString(s, RedactedPlaceholder)
	out = reCockpitToken.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
	out = reBearerToken.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
	out = reGoogleOAuth.ReplaceAllString(out, RedactedPlaceholder)
	out = reTicketParam.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
	out = reGoogleRefresh.ReplaceAllString(out, RedactedPlaceholder)
	return out
}
