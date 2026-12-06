package checks

import (
	"regexp"
	"strings"
)

// jsonOutputFlagNames are candidate names (long or short) for an output-format
// flag. A hit still needs format context to count as JSON support; see
// flagSupportsJSON.
var jsonOutputFlagNames = []string{"output", "format", "output-format", "json-output", "json", "o"}

// formatFlagLongNames are long flag names whose value selects an output format.
var formatFlagLongNames = []string{"output", "format", "output-format"}

var stdinFlagNames = []string{"from-file", "input", "stdin"}
var stdinHelpTerms = []string{"stdin", "standard input", "read from -", "pipe", "piped"}
var dataInputFlagNames = []string{"file", "data", "body", "content", "payload", "path"}

var confirmBypassFlagNames = []string{"yes", "force", "confirm", "assume-yes", "no-confirm", "non-interactive"}

var dryRunFlagNames = []string{"dry-run", "dryrun", "whatif", "simulate", "dry_run"}

var timeoutFlagNames = []string{"timeout", "request-timeout"}

var paginationFlagNames = []string{
	"page-size", "page", "per-page", "limit", "cursor",
	"offset", "page-all", "paginate",
	"max-items", "max-results", "page-token", "next-token", "starting-token", "top",
}

var retryFlagNames = []string{"retry", "retry-count", "retry-max", "retry-after", "max-retries"}
var retryHelpTerms = []string{"retry", "rate-limit", "rate limit", "throttle"}
var networkIndicatorFlags = []string{"url", "endpoint", "host", "server", "api-url", "base-url"}
var networkHelpTerms = []string{"http://", "https://", "api endpoint", "rest api", "graphql", "webhook"}
var filterFlagNames = []string{"fields", "select", "columns", "filter", "jq", "query", "field"}
var exitCodeHelpTerms = []string{"exit code", "exit status", "return code", "exit codes"}

var authTokenFlagNames = []string{
	"token",
	"api-key",
	"api-token",
	"access-token",
	"credentials",
}

// authRelatedTerms are matched as whole words (see authRelatedRe), so
// "author" and "tokenize" do not count.
var authRelatedTerms = []string{
	"auth",
	"authenticate",
	"authentication",
	"login",
	"log in",
	// A bare "token" is ambiguous (brew's "cask tokens" are package names),
	// so only credential-style tokens count.
	"api token",
	"api tokens",
	"access token",
	"access tokens",
	"auth token",
	"bearer token",
	"personal access token",
	"oauth token",
	"refresh token",
	"session token",
	"--token",
	"credential",
	"credentials",
	"api key",
	"api-key",
}

var nonInteractiveAuthFlagNames = []string{
	"token",
	"with-token",
	"token-file",
	"service-account",
	"api-key",
	"api-token",
	"access-token",
	"access-token-file",
	"credentials",
	"cred-file",
	"key-file",
	"client-secret",
	"password",
	"password-stdin",
}

var loginCommandNames = map[string]bool{
	"login":   true,
	"signin":  true,
	"sign-in": true,
}

// termsRegexp compiles a case-insensitive regexp matching any of the terms as
// a whole word: the characters immediately before and after a match must not
// be letters, digits or underscores. Unlike \b this also works for terms that
// start or end with punctuation (e.g. "read from -").
func termsRegexp(terms ...string) *regexp.Regexp {
	quoted := make([]string, len(terms))
	for i, t := range terms {
		quoted[i] = regexp.QuoteMeta(t)
	}
	return regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:` + strings.Join(quoted, "|") + `)(?:[^a-z0-9_]|$)`)
}

var (
	stdinHelpRe   = termsRegexp(stdinHelpTerms...)
	authRelatedRe = termsRegexp(authRelatedTerms...)
)
