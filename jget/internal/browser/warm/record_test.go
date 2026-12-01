package warm

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testIdentity() Identity {
	return Identity{Name: MachineName, Image: "sha256:aaaa", Ref: "ghcr.io/x/y@sha256:aaaa"}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine", "machine.json")
	want := New(testIdentity(), 41234, time.Unix(1000, 0).UTC())
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// JSON keeps wall-clock seconds only, so the clock fields are compared as instants.
	stamped, plain := got, want
	stamped.Created, stamped.Used = time.Time{}, time.Time{}
	plain.Created, plain.Used = time.Time{}, time.Time{}
	if stamped != plain {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	if !got.Created.Equal(want.Created) || !got.Used.Equal(want.Used) {
		t.Fatalf("clock = %v/%v, want %v/%v", got.Created, got.Used, want.Created, want.Used)
	}
}

func TestSaveLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "machine.json")
	if err := Save(path, New(testIdentity(), 1, time.Now())); err != nil {
		t.Fatalf("Save: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "machine.json" {
		t.Fatalf("directory holds %v, want only machine.json", entries)
	}
}

func TestLoadRejectsMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "absent.json")); err == nil {
		t.Fatal("Load of a missing record returned no error")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("Load of a corrupt record returned no error")
	}
}

func TestUsableTable(t *testing.T) {
	want := testIdentity()
	good := New(want, 41234, time.Now())
	cases := []struct {
		name string
		mut  func(*Record)
		ok   bool
	}{
		{"fresh", func(*Record) {}, true},
		{"version", func(r *Record) { r.Version = RecordVersion + 1 }, false},
		{"name", func(r *Record) { r.Name = "other" }, false},
		{"image", func(r *Record) { r.Image = "sha256:bbbb" }, false},
		{"port low", func(r *Record) { r.Port = 0 }, false},
		{"port high", func(r *Record) { r.Port = 70000 }, false},
	}
	for _, tc := range cases {
		r := good
		tc.mut(&r)
		err := Usable(r, want)
		if tc.ok && err != nil {
			t.Fatalf("%s: Usable = %v, want nil", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("%s: Usable = nil, want an error", tc.name)
		}
	}
}

func TestTouchNeverMovesBackwards(t *testing.T) {
	base := time.Unix(1000, 0)
	r := New(testIdentity(), 1234, base)
	later := Touch(r, base.Add(time.Minute))
	if !later.Used.Equal(base.Add(time.Minute)) {
		t.Fatalf("Used = %s, want %s", later.Used, base.Add(time.Minute))
	}
	back := Touch(later, base)
	if !back.Used.Equal(later.Used) {
		t.Fatalf("a clock in the past moved Used back to %s", back.Used)
	}
}

func TestCDPURL(t *testing.T) {
	r := New(testIdentity(), 41234, time.Now())
	if got, want := r.CDPURL(), "ws://127.0.0.1:41234/devtools/browser"; got != want {
		t.Fatalf("CDPURL = %q, want %q", got, want)
	}
}
