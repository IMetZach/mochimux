// Copyright (c) 2026 Zach
// SPDX-License-Identifier: MIT

package version

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStringReadsRepoVERSION(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	want, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	got := String()
	if got != strings.TrimSpace(string(want)) {
		t.Fatalf("String() = %q, want %q", got, strings.TrimSpace(string(want)))
	}
	if got != "0.1.0" {
		t.Fatalf("VERSION = %q, want 0.1.0", got)
	}
}

func TestAboutLinesCarrySuiteRepoAndLicense(t *testing.T) {
	lines := AboutLines()
	want := []string{Display, String(), Repo, Suite, License}
	joined := strings.Join(lines, "\n")
	for _, item := range want {
		if !strings.Contains(joined, item) {
			t.Errorf("AboutLines missing %q\n%s", item, joined)
		}
	}
	if !strings.Contains(joined, "commit ") {
		t.Errorf("AboutLines missing commit\n%s", joined)
	}
	if !strings.Contains(joined, "built ") {
		t.Errorf("AboutLines missing build date\n%s", joined)
	}
	report := Report()
	if !strings.HasSuffix(report, "\n") {
		t.Fatalf("Report missing trailing newline: %q", report)
	}
	if !strings.Contains(report, License) || !strings.Contains(report, Repo) {
		t.Fatalf("Report = %q", report)
	}
}

func TestStampedValuesWin(t *testing.T) {
	oldStamped, oldCommit, oldDate := stamped, commit, date
	t.Cleanup(func() {
		stamped, commit, date = oldStamped, oldCommit, oldDate
	})
	stamped = "9.9.9"
	commit = "deadbeefcafe"
	date = "2026-12-22"
	if String() != "9.9.9" {
		t.Fatalf("String() = %q", String())
	}
	if Commit() != "deadbeefcafe" {
		t.Fatalf("Commit() = %q", Commit())
	}
	if Date() != "2026-12-22" {
		t.Fatalf("Date() = %q", Date())
	}
	joined := strings.Join(AboutLines(), "\n")
	for _, item := range []string{"9.9.9", "deadbeefcafe", "2026-12-22", License, Repo, Suite} {
		if !strings.Contains(joined, item) {
			t.Errorf("stamped About missing %q\n%s", item, joined)
		}
	}
}
