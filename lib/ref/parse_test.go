package ref

import (
	"strings"
	"testing"

	"git.jmarkin.ru/jmarkin/agent-tools/lib/errs"
)

func TestParse(t *testing.T) {
	t.Setenv("REF_TEST_NAME", "literal-value")
	cases := []struct {
		name    string
		value   string
		want    parsed
		wantErr bool
	}{
		{name: "literal passes through", value: "hunter2", want: parsed{literal: "hunter2"}},
		{name: "empty stays empty", value: "", want: parsed{literal: ""}},
		{name: "braces inside text are not a reference", value: "a{{b}}c", wantErr: true},
		{name: "leading text is refused", value: "prefix-{{env:X}}", wantErr: true},
		{name: "trailing text is refused", value: "{{env:X}}-suffix", wantErr: true},
		{name: "unterminated is refused", value: "{{env:X", wantErr: true},
		{name: "no source is refused", value: "{{env}}", wantErr: true},
		{name: "empty argument is refused", value: "{{env:}}", wantErr: true},
		{name: "unknown source is refused", value: "{{nope:x}}", wantErr: true},
		{name: "backend on env is refused", value: "{{env.dev:x}}", wantErr: true},
		{name: "keyring needs both halves", value: "{{keyring:jmdb}}", wantErr: true},
		{name: "vault needs a field", value: "{{vault:kv/team}}", wantErr: true},
		{name: "vault needs both halves", value: "{{vault:kv/#password}}", wantErr: true},
		{
			name:  "spaces inside the braces are trimmed",
			value: "{{ env:NAME }}",
			want:  parsed{isRef: true, ref: reference{source: SourceEnv, arg: "NAME"}},
		},
		{
			name:  "env reference",
			value: "{{env:REF_TEST_NAME}}",
			want:  parsed{isRef: true, ref: reference{source: SourceEnv, arg: "REF_TEST_NAME"}},
		},
		{
			name:  "keyring splits at the first slash",
			value: "{{keyring:jmdb/prod/primary}}",
			want:  parsed{isRef: true, ref: reference{source: SourceKeyring, arg: "jmdb/prod/primary"}},
		},
		{
			name:  "vault reference carries its field",
			value: "{{vault:kv/team/ci#token}}",
			want: parsed{isRef: true, ref: reference{
				source: SourceVault, arg: "kv/team/ci", field: "token"}},
		},
		{
			name:  "a named backend names the table",
			value: "{{vault.dev:kv/team/ci#token}}",
			want: parsed{isRef: true, ref: reference{
				source: SourceVault, backend: "dev", arg: "kv/team/ci", field: "token"}},
		},
		{
			name:  "an escaped opening brace is a literal",
			value: "{{{vault:kv/x/y#password}}",
			want:  parsed{literal: "{{vault:kv/x/y#password}}"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := parse(testCase.value, "some.key")
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("parse(%q) = %+v, want an error", testCase.value, got)
				}
				if code := errs.CodeOf(err); code != errs.Config {
					t.Fatalf("parse(%q) code = %d, want %d", testCase.value, code, errs.Config)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse(%q): %v", testCase.value, err)
			}
			if got != testCase.want {
				t.Fatalf("parse(%q) = %+v, want %+v", testCase.value, got, testCase.want)
			}
		})
	}
}

func TestParseNamesTheKey(t *testing.T) {
	_, err := parse("{{nope:x}}", "connections.prod.url")
	if err == nil {
		t.Fatal("parse of an unknown source succeeded")
	}
	if want := "connections.prod.url"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name the config key %q", err.Error(), want)
	}
}

func TestReferenceAcceptsOnlyWholeReferences(t *testing.T) {
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "env", value: "{{env:NAME}}", valid: true},
		{name: "spaces", value: "{{ env: NAME }}", valid: true},
		{name: "keyring", value: "{{keyring:service/account/nested}}", valid: true},
		{name: "vault", value: "{{vault:kv/team#token}}", valid: true},
		{name: "named vault", value: "{{vault.dev:kv/team#token}}", valid: true},
		{name: "literal", value: "synthetic-secret"},
		{name: "embedded opener", value: "secret{{tail"},
		{name: "prefix", value: "secret{{env:NAME}}"},
		{name: "suffix", value: "{{env:NAME}}secret"},
		{name: "unterminated", value: "{{env:NAME"},
		{name: "unknown source", value: "{{nope:secret}}"},
		{name: "missing source", value: "{{secret}}"},
		{name: "empty arg", value: "{{env: }}"},
		{name: "incomplete keyring", value: "{{keyring:service}}"},
		{name: "named keyring", value: "{{keyring.dev:service/account}}"},
		{name: "empty backend", value: "{{vault.:kv/team#token}}"},
		{name: "missing field", value: "{{vault:kv/team}}"},
		{name: "adjacent references", value: "{{env:A}}{{env:B}}"},
		{name: "nested reference", value: "{{env:{{env:B}}}}"},
		{name: "escaped", value: "{{{env:NAME}}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, valid := Reference(tc.value)
			want := ""
			if tc.valid {
				want = tc.value
			}
			if valid != tc.valid || got != want {
				t.Fatalf("Reference(%q) = %q, %t; want %q, %t", tc.value, got, valid, want, tc.valid)
			}
		})
	}
}
