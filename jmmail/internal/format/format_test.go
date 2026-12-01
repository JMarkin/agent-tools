package format

import "testing"

func TestLinesCompactContract(t *testing.T) {
	rows := []Row{
		{ShortID: "9f3c2a1", Date: "2026-11-12T09:14", Unread: true, Sender: "Ivan <ip@example.com>", Subject: "Re: стенд"},
		{ShortID: "1b8d4e7", Date: "2026-11-11T18:02", Unread: false, Sender: "hr@example.com", Subject: "Форма"},
	}
	got, cut := Lines(rows, 0)
	want := "9f3c2a1 2026-11-12T09:14 [u] Ivan <ip@example.com> Re: стенд\n" +
		"1b8d4e7 2026-11-11T18:02 [r] hr@example.com Форма"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if cut {
		t.Error("no budget must not report a cut")
	}
}

func TestLinesBudgetCut(t *testing.T) {
	rows := []Row{
		{ShortID: "aaaaaaa", Date: "2026-11-12T09:14", Sender: "a@example.com", Subject: "one"},
		{ShortID: "bbbbbbb", Date: "2026-11-12T09:15", Sender: "b@example.com", Subject: "two"},
	}
	got, cut := Lines(rows, 40)
	if !cut {
		t.Error("expected the budget to cut the output")
	}
	if len(got) > 40 {
		t.Errorf("output %d bytes exceeds budget", len(got))
	}
}

func TestMessageText(t *testing.T) {
	msg := Message{
		Row:         Row{ShortID: "9f3c2a1", Date: "2026-11-12T09:14", Sender: "ip@example.com", Subject: "Стенд"},
		Recipients:  []string{"me@example.com"},
		Body:        "тело",
		Attachments: []string{"report.pdf (12 KiB)"},
	}
	got := msg.Text()
	for _, want := range []string{"id: 9f3c2a1", "to: me@example.com", "attachments: report.pdf", "тело"} {
		if !contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestBudget(t *testing.T) {
	cases := map[string]struct {
		want int
		ok   bool
		raw  string
	}{
		"empty":     {raw: "", want: 0, ok: true},
		"unlimited": {raw: "-1", want: 0, ok: true},
		"number":    {raw: "20000", want: 20000, ok: true},
		"garbage":   {raw: "abc", want: 0, ok: false},
	}
	for name, tc := range cases {
		got, ok := Budget(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %d/%v, want %d/%v", name, got, ok, tc.want, tc.ok)
		}
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle || indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
