package folder

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amirdallal/takeout-receipt/internal/target"
)

func write(t *testing.T, dir, rel, data string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, dir string) target.Target {
	t.Helper()
	f, ok := target.Lookup(Kind)
	if !ok {
		t.Fatal("folder target is not registered")
	}
	tg, err := f.Open(context.Background(), target.Values{Plain: map[string]string{FieldPath: dir}})
	if err != nil {
		t.Fatal(err)
	}
	return tg
}

func TestListsRegularFilesOnly(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	write(t, dir, "a.jpg", "aaaa")
	write(t, dir, "2019/b.jpg", "bb")
	write(t, outside, "secret.jpg", "outside")
	linked := os.Symlink(outside, filepath.Join(dir, "link")) == nil
	if os.Symlink(filepath.Join(outside, "secret.jpg"), filepath.Join(dir, "file-link.jpg")) != nil {
		linked = false
	}

	tg := open(t, dir)
	var refs []string
	sizes := map[string]int64{}
	links := 0
	for a, err := range tg.Assets(context.Background()) {
		if err != nil { // links are not followed, and each is reported as unlisted (B-4)
			links++
			continue
		}
		if a.State != target.StateActive || a.Ref != a.Path {
			t.Errorf("asset %+v", a)
		}
		refs = append(refs, a.Ref)
		sizes[a.Ref] = a.Size
	}
	if want := []string{"2019/b.jpg", "a.jpg"}; !slices.Equal(refs, want) {
		t.Fatalf("refs %v, want %v (links created: %v)", refs, want, linked)
	}
	if linked && links != 2 {
		t.Fatalf("%d link errors, want 2", links)
	}
	if sizes["a.jpg"] != 4 || sizes["2019/b.jpg"] != 2 {
		t.Fatalf("sizes %v", sizes)
	}
	rc, err := tg.Open(context.Background(), "2019/b.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "bb" {
		t.Fatalf("read %q", b)
	}
}

func TestOpenRefusesUnlistedFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.jpg", "a")
	tg := open(t, dir)
	for _, ref := range []string{"a.jpg", "../a.jpg", filepath.Join(dir, "a.jpg")} {
		var ae *target.AccessError
		if _, err := tg.Open(context.Background(), ref); !errors.As(err, &ae) || ae.Reason != ReasonUnknownFile {
			t.Errorf("Open(%q) before listing: %v", ref, err)
		}
	}
}

func TestDescribe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Photos")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	d := open(t, dir).Describe()
	if d.Kind != Kind || d.Name != "My Photos" {
		t.Fatalf("%+v", d)
	}
	if !slices.Contains(d.Capabilities, target.CapBytes) || slices.Contains(d.Capabilities, target.CapCaptureTime) {
		t.Fatalf("capabilities %v", d.Capabilities)
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "file.jpg", "x")
	cases := map[string]string{
		"":                                 ReasonNotFound,
		filepath.Join(dir, "missing"):      ReasonNotFound,
		filepath.Join(dir, "file.jpg"):     ReasonNotADir,
		filepath.Join(dir, "missing", "x"): ReasonNotFound,
	}
	for p, reason := range cases {
		_, err := Factory{}.Open(context.Background(), target.Values{Plain: map[string]string{FieldPath: p}})
		var ae *target.AccessError
		if !errors.As(err, &ae) || ae.Reason != reason {
			t.Errorf("Open(%q) = %v, want reason %s", p, err, reason)
		}
	}
}
