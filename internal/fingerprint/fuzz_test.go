package fingerprint

import (
	"bytes"
	"testing"
)

// FuzzContent checks that no input panics, that a result is deterministic,
// and that ok and sum agree. Seeds are every fixture and variant.
func FuzzContent(f *testing.F) {
	for _, fam := range families(f) {
		f.Add(fam.base)
		for _, v := range append(fam.same, fam.diff...) {
			f.Add(v.data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		sum, kind, ok, err := Content(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("err from an in-memory reader: %v", err)
		}
		if ok != (sum != "") {
			t.Fatalf("ok=%v but sum=%q", ok, sum)
		}
		sum2, kind2, ok2, _ := Content(bytes.NewReader(data))
		if sum != sum2 || kind != kind2 || ok != ok2 {
			t.Fatalf("not deterministic")
		}
	})
}
