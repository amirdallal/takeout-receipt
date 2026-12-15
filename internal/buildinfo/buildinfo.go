// Package buildinfo reports the tool's name, version and commit.
//
// Release builds set Version and Commit with -ldflags
// "-X github.com/amirdallal/takeout-receipt/internal/buildinfo.Version=v1.2.3 ...". Other builds
// fall back to what the Go toolchain recorded (go install @version, or the VCS revision).
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// Name is the tool's name as written into receipts.
const Name = "takeout-receipt"

// Set by -ldflags at release time.
var (
	Version = ""
	Commit  = ""
)

// Info is the resolved build identity.
type Info struct {
	Version string
	Commit  string
}

// Get returns the build identity. Version is never empty ("devel" when nothing better is known);
// Commit is empty or 7 to 40 lowercase hex characters.
func Get() Info {
	info := Info{Version: Version, Commit: Commit}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && info.Commit == "" {
				info.Commit = s.Value
			}
		}
	}
	if info.Version == "" {
		info.Version = "devel"
	}
	info.Commit = strings.ToLower(info.Commit)
	if len(info.Commit) > 12 {
		info.Commit = info.Commit[:12]
	}
	return info
}
