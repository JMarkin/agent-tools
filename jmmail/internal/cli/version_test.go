package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionAndVerboseFlags(t *testing.T) {
	original := Version
	Version = "unit-version"
	t.Cleanup(func() { Version = original })
	for _, flag := range []string{"-v", "-vv", "-vvv"} {
		t.Run(flag, func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			root := newRoot(&out)
			root.SetErr(&diagnostic)
			root.SetArgs([]string{flag, "--version"})
			if err := root.Execute(); err != nil {
				t.Fatal("version should not require configuration")
			}
			if out.String() != "jmmail version unit-version\n" || diagnostic.Len() != 0 {
				t.Fatal("version payload changed")
			}
			count, err := root.PersistentFlags().GetCount("verbose")
			if err != nil || count != strings.Count(flag, "v") {
				t.Fatal("verbosity shorthand was treated as version")
			}
		})
	}
}
