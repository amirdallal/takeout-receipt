package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// noList takes away the right to list dir until the test ends. It skips where a mode cannot do
// that: on Windows, and for root.
func noList(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not stop a listing on Windows")
	}
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("this user can list any folder")
	}
}

// A run that cannot open the export or the target writes nothing: the files of an earlier good
// run stay byte for byte, and where there were none, none appear.
func TestRunThatNeverStartedWritesNothing(t *testing.T) {
	cases := map[string]func(t *testing.T, src, tgt string) (string, string){
		"mistyped zip name": func(t *testing.T, src, tgt string) (string, string) {
			return filepath.Join(filepath.Dir(src), "takeout-20261214T190939Z-1-001.zip"), tgt
		},
		"not a Takeout file": func(t *testing.T, src, tgt string) (string, string) {
			dir := writeTree(t, filepath.Join(filepath.Dir(src), "other"), map[string][]byte{"notes.zip": []byte("x")})
			return filepath.Join(dir, "notes.zip"), tgt
		},
		"folder of zip parts": func(t *testing.T, src, tgt string) (string, string) {
			return writeTree(t, filepath.Join(filepath.Dir(src), "zips"),
				map[string][]byte{"takeout-20261214T190939Z-1-001.zip": []byte("x")}), tgt
		},
		"missing target": func(t *testing.T, src, tgt string) (string, string) {
			return src, tgt + "-gone"
		},
		"target is a file": func(t *testing.T, src, tgt string) (string, string) {
			return src, filepath.Join(tgt, "a.png")
		},
		"unreadable export folder": func(t *testing.T, src, tgt string) (string, string) {
			noList(t, src)
			return src, tgt
		},
		"unreadable target": func(t *testing.T, src, tgt string) (string, string) {
			noList(t, tgt)
			return src, tgt
		},
	}
	for name, breakIt := range cases {
		for _, share := range []bool{false, true} {
			for _, earlier := range []bool{true, false} {
				sub := name
				if share {
					sub += ", share"
				}
				if !earlier {
					sub += ", no earlier files"
				}
				t.Run(sub, func(t *testing.T) {
					root := t.TempDir()
					src := writeTree(t, filepath.Join(root, "export"), map[string][]byte{"a.png": png1(10)})
					tgt := writeTree(t, filepath.Join(root, "target"), map[string][]byte{"a.png": png1(10)})
					outDir := t.TempDir()
					check := func(src, tgt string) (int, string, string) {
						args := []string{"check", "--takeout", src, "--target", tgt, "--out", filepath.Join(outDir, "r.json")}
						if share {
							args = append(args, "--share")
						}
						return runArgs(t, args...)
					}
					want := 0
					if earlier {
						if code, _, stderr := check(src, tgt); code != exitAllAccountedFor {
							t.Fatalf("first run: exit %d (%s)", code, stderr)
						}
						if want = 2; share {
							want = 4
						}
					}
					before := readAll(t, outDir)
					if len(before) != want {
						t.Fatalf("%d files after the first run, want %d", len(before), want)
					}

					badSrc, badTgt := breakIt(t, src, tgt)
					code, stdout, stderr := check(badSrc, badTgt)
					if code != exitIncomplete {
						t.Errorf("exit %d, want %d (%s)", code, exitIncomplete, stderr)
					}
					if n := strings.Count(stderr, notStartedNote); n != 1 {
						t.Errorf("stderr says %d times that nothing was written, want once:\n%s", n, stderr)
					}
					if stdout != "" {
						t.Errorf("stdout names a result:\n%s", stdout)
					}
					after := readAll(t, outDir)
					if len(after) != len(before) {
						t.Errorf("%d files before, %d after", len(before), len(after))
					}
					for name, b := range before {
						if !bytes.Equal(after[name], b) {
							t.Errorf("%s was replaced", name)
						}
					}
				})
			}
		}
	}
}

// readAll returns the content of every file directly in dir.
func readAll(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, de := range des {
		b, err := os.ReadFile(filepath.Join(dir, de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[de.Name()] = b
	}
	return out
}
