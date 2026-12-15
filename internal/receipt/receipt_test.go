package receipt

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// encodeOK encodes r and fails the test on error.
func encodeOK(t *testing.T, r *Receipt) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Encode(&buf, r); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	return buf.Bytes()
}

// validateWhole validates a complete document against the root schema, independently of the
// envelope-plus-rows path Encode takes.
func validateWhole(t *testing.T, b []byte) error {
	t.Helper()
	sc, err := schemas()
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	return validateJSON(sc.root, b, "document")
}

func TestRoundTrip(t *testing.T) {
	full := sampleReceipt()
	for name, r := range map[string]*Receipt{"full": full, "share": Redact(full)} {
		t.Run(name, func(t *testing.T) {
			b := encodeOK(t, r)
			if err := validateWhole(t, b); err != nil {
				t.Fatalf("encoded receipt fails the schema: %v", err)
			}
			got, err := Decode(bytes.NewReader(b))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if !reflect.DeepEqual(got, r) {
				g, _ := json.MarshalIndent(got, "", " ")
				w, _ := json.MarshalIndent(r, "", " ")
				t.Fatalf("round trip changed the receipt\n got: %s\nwant: %s", g, w)
			}
		})
	}
}

func TestSampleCoversEveryOutcomeInput(t *testing.T) {
	r := sampleReceipt()
	want := StatusCounts{Matched: 2, Partial: 1, Lost: 1, Skipped: 1, Error: 1, NotChecked: 1}
	if r.Totals.ByStatus != want {
		t.Fatalf("by_status = %+v, want %+v", r.Totals.ByStatus, want)
	}
	if r.Totals.NeedsReview != 4 { // probable+trashed, partial, skipped, not_checked
		t.Fatalf("needs_review = %d, want 4", r.Totals.NeedsReview)
	}
	if r.Verdict.Outcome != OutcomeItemsMissing {
		t.Fatalf("verdict = %s", r.Verdict.Outcome)
	}
}

func TestRedactRemovesIdentifyingData(t *testing.T) {
	full := sampleReceipt()
	b := encodeOK(t, Redact(full))
	for _, s := range []string{"IMG_", "Trip", "photos.example.org", "takeout-2026", "20261201", "asset-", "2.4.0", "aaaa", "2025-", "2026-12-13"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("share-mode receipt still contains %q", s)
		}
	}
	if full.Items[0].Components[0].Path == "" || full.Source.Name == "" {
		t.Fatal("Redact modified its input")
	}
}

// TestSchemaRejects mutates a valid encoded receipt and expects the schema to reject it.
func TestSchemaRejects(t *testing.T) {
	cases := map[string]func(m map[string]any){
		"missing run.id":            func(m map[string]any) { delete(obj(m, "run"), "id") },
		"missing item review":       func(m map[string]any) { delete(item(m, 0), "review") },
		"wrong type totals.items":   func(m map[string]any) { obj(m, "totals")["items"] = "7" },
		"wrong type component size": func(m map[string]any) { comp0(m)["size_bytes"] = 1.5 },
		"unknown field":             func(m map[string]any) { item(m, 0)["note"] = "x" },
		"unknown status":            func(m map[string]any) { item(m, 0)["status"] = "found" },
		"absolute path":             func(m map[string]any) { comp0(m)["path"] = "D:/Photos/IMG_0001.jpg" },
		"absolute unix path":        func(m map[string]any) { comp0(m)["path"] = "/srv/photos/IMG_0001.jpg" },
		"user_count fail":           func(m map[string]any) { checks(m)[2].(map[string]any)["status"] = "fail" },
		"share keeps a path": func(m map[string]any) {
			shareEnvelope(m)
			m["items"] = []any{map[string]any{
				"id": "i1", "kind": "photo", "status": "lost", "level": "none", "review": false,
				"components": []any{map[string]any{
					"role": "primary", "status": "lost", "ext": "jpg", "path": "Takeout/IMG_0001.jpg",
					"match": map[string]any{"level": "none", "reason": "not_found"},
				}},
			}}
		},
		"share keeps target name": func(m map[string]any) {
			shareEnvelope(m)
			obj(m, "target")["name"] = "photos.example.org"
		},
		"share keeps part name": func(m map[string]any) {
			shareEnvelope(m)
			obj(m, "source")["parts"].([]any)[0].(map[string]any)["name"] = "takeout-x-001.zip"
		},
		"null checks": func(m map[string]any) { m["checks"] = nil },
	}
	valid := encodeOK(t, sampleReceipt())
	t.Run("share envelope alone is valid", func(t *testing.T) {
		var m map[string]any
		_ = json.Unmarshal(valid, &m)
		shareEnvelope(m)
		b, _ := json.Marshal(m)
		if err := validateWhole(t, b); err != nil {
			t.Fatalf("control case rejected, so the share cases prove nothing: %v", err)
		}
	})
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(valid, &m); err != nil {
				t.Fatal(err)
			}
			mutate(m)
			b, _ := json.Marshal(m)
			if err := validateWhole(t, b); err == nil {
				t.Fatal("schema accepted an invalid receipt")
			}
		})
	}
}

// TestEncodeRefusesBrokenInvariants: a receipt whose derived fields disagree with its rows is
// not written at all.
func TestEncodeRefusesBrokenInvariants(t *testing.T) {
	cases := map[string]func(r *Receipt){
		"totals off":          func(r *Receipt) { r.Totals.Items++ },
		"verdict wrong":       func(r *Receipt) { r.Verdict.Outcome = OutcomeAllAccountedFor },
		"item status wrong":   func(r *Receipt) { r.Items[3].Status = StatusMatched },
		"review flag dropped": func(r *Receipt) { r.Items[2].Review = false },
		"matched with none":   func(r *Receipt) { r.Items[0].Components[0].Match.Level = LevelNone },
		"bad id sequence":     func(r *Receipt) { r.Items[1].ID = "i9" },
		"bad digest":          func(r *Receipt) { r.Items[0].Components[0].Digests.SHA256 = "XYZ" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := sampleReceipt()
			mutate(r)
			var buf bytes.Buffer
			err := Encode(&buf, r)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Encode error = %v, want ErrInvalid", err)
			}
			if buf.Len() != 0 {
				t.Fatalf("Encode wrote %d bytes for an invalid receipt", buf.Len())
			}
		})
	}
}

func TestDecodeIsTolerant(t *testing.T) {
	b := encodeOK(t, sampleReceipt())
	mine := `"schema_version":"` + SchemaVersion + `"`
	newer := strings.Replace(string(b), mine, `"schema_version":"1.7","future_field":true`, 1)
	if _, err := Decode(strings.NewReader(newer)); err != nil {
		t.Fatalf("a %s reader must read a 1.7 receipt: %v", SchemaVersion, err)
	}
	older := strings.Replace(string(b), mine, `"schema_version":"1.0"`, 1)
	if _, err := Decode(strings.NewReader(older)); err != nil {
		t.Fatalf("a 1.0 receipt must still be readable: %v", err)
	}
	v2 := strings.Replace(string(b), mine, `"schema_version":"2.0"`, 1)
	if _, err := Decode(strings.NewReader(v2)); err == nil {
		t.Fatal("Decode accepted a 2.x receipt")
	}
}

// shareEnvelope turns a decoded full receipt into a valid share-mode one with no items, so each
// share case adds back exactly one forbidden field.
func shareEnvelope(m map[string]any) {
	run := obj(m, "run")
	run["redaction"] = "share"
	delete(run, "started_at")
	delete(run, "finished_at")
	delete(run, "platform")
	delete(obj(run, "tool"), "commit")
	delete(obj(m, "totals"), "bytes")
	src, tgt := obj(m, "source"), obj(m, "target")
	delete(src, "name")
	delete(src, "export_stamp")
	for _, p := range src["parts"].([]any) {
		delete(p.(map[string]any), "name")
		delete(p.(map[string]any), "size_bytes")
	}
	delete(tgt, "name")
	delete(tgt, "server_version")
	m["items"] = []any{}
}

func obj(m map[string]any, k string) map[string]any { return m[k].(map[string]any) }
func checks(m map[string]any) []any                 { return m["checks"].([]any) }
func item(m map[string]any, i int) map[string]any   { return m["items"].([]any)[i].(map[string]any) }
func comp0(m map[string]any) map[string]any {
	return item(m, 0)["components"].([]any)[0].(map[string]any)
}
