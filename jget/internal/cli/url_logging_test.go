package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestURLLoggingSSRFRefusal(t *testing.T) {
	inTempHome(t)
	workDir(t)
	t.Setenv("JGET_SSRF_ALLOWLIST", "")
	const target = "http://unregistered-user:unregistered-password@127.0.0.1:1/private-path?access_token=unregistered-query#unregistered-fragment"
	for count := range 4 {
		var stdout, stderr bytes.Buffer
		args := []string{"fetch", target, "--cookies=none"}
		if count > 0 {
			args = append(args, "-"+strings.Repeat("v", count))
		}
		code := Main(args, &stdout, &stderr)
		if code != 9 || stdout.Len() != 0 {
			t.Fatalf("verbosity %d: code=%d stdout=%q stderr=%s", count, code, stdout.String(), stderr.String())
		}
		got := stderr.String()
		for _, secret := range []string{"unregistered-user", "unregistered-password", "unregistered-query", "unregistered-fragment", "private-path"} {
			if strings.Contains(got, secret) {
				t.Fatalf("private URL data in stderr: %s", got)
			}
		}
		if count > 0 && !strings.Contains(got, "info: fetch http://127.0.0.1:1") {
			t.Fatalf("missing fetch origin: %s", got)
		}
	}
}
