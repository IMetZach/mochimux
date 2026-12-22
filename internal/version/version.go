// Copyright (c) 2026 Zach
// SPDX-License-Identifier: MIT

// Package version reports the MochiMux release string, commit, and build
// date. Linker stamps win. An unstamped binary reads VERSION and, when
// present, the Go build info.
package version

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

const (
	// Display is the suite display name.
	Display = "MochiMux"
	// Repo is the GitHub repository URL.
	Repo = "https://github.com/IMetZach/mochimux"
	// License is the SPDX identifier.
	License = "MIT"
	// Suite is the NuriNet suite name.
	Suite = "NuriNet"
)

// stamped, commit, and date are set by -ldflags:
//
//	-X github.com/IMetZach/mochimux/internal/version.stamped=$(VERSION)
//	-X github.com/IMetZach/mochimux/internal/version.commit=<git>
//	-X github.com/IMetZach/mochimux/internal/version.date=<utc>
var (
	stamped string
	commit  string
	date    string
)

// String returns the version. A linker stamp wins. Otherwise VERSION is read
// from the working directory, the executable directory, and their parents.
func String() string {
	if v := strings.TrimSpace(stamped); v != "" {
		return v
	}
	for _, path := range candidates() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if v := strings.TrimSpace(string(data)); v != "" {
			return v
		}
	}
	return "unknown"
}

// Commit returns the VCS revision. A linker stamp wins. Otherwise the Go
// build info revision is used, shortened to 12 hex digits when it is longer.
func Commit() string {
	if v := strings.TrimSpace(commit); v != "" {
		return v
	}
	if rev := vcsSetting("vcs.revision"); rev != "" {
		if len(rev) > 12 {
			return rev[:12]
		}
		return rev
	}
	return "unknown"
}

// Date returns the build date. A linker stamp wins. Otherwise the Go build
// info VCS time is used, truncated to YYYY-MM-DD when it is an RFC 3339 stamp.
func Date() string {
	if v := strings.TrimSpace(date); v != "" {
		return v
	}
	if t := vcsSetting("vcs.time"); t != "" {
		if len(t) >= 10 && t[4] == '-' && t[7] == '-' {
			return t[:10]
		}
		return t
	}
	return "unknown"
}

// AboutLines is the CLI version report: display name, version, commit, build
// date, source, suite, and license.
func AboutLines() []string {
	return []string{
		Display,
		String(),
		"commit " + Commit(),
		"built " + Date(),
		Repo,
		Suite,
		License,
	}
}

// Report is the multi-line CLI version text, including a trailing newline.
func Report() string {
	return strings.Join(AboutLines(), "\n") + "\n"
}

func vcsSetting(key string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == key {
			return strings.TrimSpace(setting.Value)
		}
	}
	return ""
}

func candidates() []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		out = append(out, path)
	}
	if wd, err := os.Getwd(); err == nil {
		addWalk(wd, add)
	}
	if exe, err := os.Executable(); err == nil {
		addWalk(filepath.Dir(exe), add)
	}
	return out
}

func addWalk(start string, add func(string)) {
	dir := start
	for i := 0; i < 6; i++ {
		add(filepath.Join(dir, "VERSION"))
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}
