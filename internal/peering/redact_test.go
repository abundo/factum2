package peering

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	msg := "eAPI error 1000: password 0 s3cret failed; password 7 othersecret; leak s3cret"
	got := RedactSecrets(msg, []string{"s3cret", "othersecret"})
	if strings.Contains(got, "s3cret") || strings.Contains(got, "othersecret") {
		t.Fatalf("secret survived: %s", got)
	}
	if !strings.Contains(got, "password 0 ***") || !strings.Contains(got, "password 7 ***") {
		t.Fatalf("password token = %s", got)
	}
	if !strings.Contains(got, "leak ***") {
		t.Fatalf("raw secret = %s", got)
	}
}
