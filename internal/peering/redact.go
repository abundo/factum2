package peering

import (
	"regexp"
	"sort"
	"strings"
)

// passwordToken matches the shipped EOS type-0 and type-7 password lines.
// The token after the type is the secret.
var passwordToken = regexp.MustCompile(`password [07] \S+`)

// ForgottenWithoutPush is the audit string stored when an operator drops a
// pushed session without sending `no neighbor`.
const ForgottenWithoutPush = "forgotten without push"

// RedactSecrets replaces password 0 and password 7 tokens, then every raw
// secret loaded for this apply. Call it before slog and before last_error.
func RedactSecrets(msg string, secrets []string) string {
	msg = passwordToken.ReplaceAllStringFunc(msg, func(s string) string {
		fields := strings.Fields(s)
		if len(fields) < 3 {
			return "password ***"
		}
		return fields[0] + " " + fields[1] + " ***"
	})
	ordered := append([]string(nil), secrets...)
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	for _, secret := range ordered {
		if secret == "" {
			continue
		}
		msg = strings.ReplaceAll(msg, secret, "***")
	}
	return msg
}
