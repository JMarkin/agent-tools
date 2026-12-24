package md

import "testing"

const patchMacro = `<ac:structured-macro ac:name="toc" ac:macro-id='keep'></ac:structured-macro>`

const patchCode = `<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[x > y
</ac:plain-text-body></ac:structured-macro><p>old</p><ac:structured-macro><ac:plain-text-body>
]]></ac:plain-text-body></ac:structured-macro>`

func TestPagePatchGolden(t *testing.T) {
	const prefix = "<p data-id='keep'>A &amp; B</p>\r\n"
	for _, tc := range []struct {
		name, source string
		patch        Patch
		want         string
	}{
		{"adjacent code", patchCode + "<p>safe</p>", Patch{OldText: "safe", Replacement: "new"}, patchCode + "<p>new</p>"},
		{"adjacent macro", prefix + `<p>old</p>` + patchMacro, Patch{Lines: "3", Replacement: "**new**"}, prefix + "<p><strong>new</strong></p>\n" + patchMacro},
		{"multiline", `<p>one</p><p>two</p><p>three</p>`, Patch{Lines: ":3", Replacement: "первый\n\nвторой"}, "<p>первый</p>\n<p>второй</p>\n<p>three</p>"},
		{"duplicate paragraph by index", `<p>same</p><p>same</p>`, Patch{Lines: "3:", Replacement: "last"}, "<p>same</p><p>last</p>\n"},
		{"literal unicode", patchMacro + `<p>До ёжика после</p>`, Patch{OldText: "ёжика", Replacement: "猫"}, patchMacro + `<p>До 猫 после</p>`},
		{"escape", `<p>A old Z</p>`, Patch{OldText: "old", Replacement: "<tag> & **raw**"}, `<p>A &lt;tag&gt; &amp; **raw** Z</p>`},
		{"deletion", prefix + `<p>remove me</p>`, Patch{OldText: "remove ", Replacement: ""}, prefix + `<p>me</p>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.patch.Apply(tc.source)
			if err != nil || got != tc.want {
				t.Fatalf("splice = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestPagePatchRejectsLossyMappings(t *testing.T) {
	for _, tc := range []struct{ name, source, lines, old string }{
		{"absent", "<p>x</p>", "", "old"},
		{"duplicate", "<p>old</p><p>old</p>", "", "old"},
		{"overlap", "<p>aaa</p>", "", "aa"},
		{"entity split", "<p>old &amp; x</p>", "", "amp"},
		{"entity normalization", "<p>&#111;ld</p>", "", "old"},
		{"inline boundary", "<p>o<span>ld</span></p>", "", "old"},
		{"layout", "<ac:layout><ac:layout-cell><p>old</p></ac:layout-cell></ac:layout>", "1", ""},
		{"table", "<table><tr><td><p>old</p></td></tr></table>", "", "old"},
		{"CDATA fake paragraph", patchCode, "", "old"},
		{"CDATA paragraph", "<p><![CDATA[old]]></p>", "", "old"},
		{"code", "<pre><code>old</code></pre>", "", "old"},
		{"attributes", `<p class="x">old</p>`, "1", ""},
		{"formatted", "<p><em>old</em></p>", "1", ""},
		{"hidden macro", "<p>a</p>" + patchMacro + "<p>b</p>", "1:3", ""},
		{"blank line", "<p>a</p><p>b</p>", "2", ""},
		{"past end", "<p>a</p>", "1:2", ""},
		{"partial block", "<p>a<br/>b</p>", "1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Patch{Lines: tc.lines, OldText: tc.old, Replacement: "new"}
			if _, err := p.Apply(tc.source); err == nil {
				t.Fatal("accepted unsafe splice")
			}
		})
	}
}
