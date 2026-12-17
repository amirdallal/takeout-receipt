package receipt

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A-10, B-8: the shareable copy drops run times, byte totals, part sizes, platform and commit,
// and carries a fresh run id.
func TestA10RedactDropsRunFactsAndSizes(t *testing.T) {
	full := sampleReceipt()
	sh := Redact(full)
	b := encodeOK(t, sh)
	if err := validateWhole(t, b); err != nil {
		t.Fatalf("share receipt fails the schema: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	run := obj(m, "run")
	for _, k := range []string{"started_at", "finished_at", "platform"} {
		if _, ok := run[k]; ok {
			t.Errorf("share run keeps %q", k)
		}
	}
	if _, ok := obj(run, "tool")["commit"]; ok {
		t.Error("share run keeps tool.commit")
	}
	if run["id"] == full.Run.ID || !strings.Contains(string(b), `"id":"`) {
		t.Errorf("share run id %v is the original's", run["id"])
	}
	if _, ok := obj(m, "totals")["bytes"]; ok {
		t.Error("share totals keep bytes")
	}
	for _, p := range obj(m, "source")["parts"].([]any) {
		if _, ok := p.(map[string]any)["size_bytes"]; ok {
			t.Error("share part keeps size_bytes")
		}
	}
	if again := Redact(full); again.Run.ID == sh.Run.ID {
		t.Error("two shareable copies share a run id")
	}
}

// A-11: free-form or unknown values never reach a shareable copy; they become generic labels.
func TestA11RedactAllowListsValues(t *testing.T) {
	r := sampleReceipt()
	r.Run.Tool.Version = "jane.doe@example.com"
	r.Run.Options.ImporterProfile = ImporterProfile{Name: "janes_importer", RulesVersion: "jane-rules"}
	r.Run.Options.RulesVersion = "jane-rv"
	r.Target.Kind = "janeserver"
	r.Target.Capabilities = append(r.Target.Capabilities, "jane_cap")
	r.Checks = append(r.Checks, Check{ID: "jane.check", Status: CheckWarn, Detail: "jane_detail"})
	r.Items[3].Kind = "jane_kind"
	r.Items[3].Components[0].Ext = "janeext"
	r.Items[3].Components[0].Match.Reason = "jane_reason"
	r.Items[0].Components[0].Match.Evidence.Algo = "jane/algo"
	Derive(r)
	b := encodeOK(t, Redact(r))
	if bytes.Contains(bytes.ToLower(b), []byte("jane")) {
		t.Fatalf("share copy keeps a free-form value: %s", b)
	}
	sh := Redact(r)
	if sh.Run.Tool.Version != "unknown" || sh.Items[3].Kind != "other" || sh.Items[3].Components[0].Ext != "other" ||
		sh.Items[3].Components[0].Match.Reason != "other" {
		t.Fatalf("generic labels missing: version %q kind %q ext %q reason %q", sh.Run.Tool.Version,
			sh.Items[3].Kind, sh.Items[3].Components[0].Ext, sh.Items[3].Components[0].Match.Reason)
	}
	if sh.Verdict != r.Verdict || sh.Totals.ByStatus != r.Totals.ByStatus {
		t.Fatal("generic labels changed the result")
	}
	if v := Redact(sampleReceipt()).Run.Tool.Version; v != "0.0.0-test" {
		t.Fatalf("an allow-listed version was replaced: %q", v)
	}
}

// A-10: the schema itself refuses a share receipt that keeps a removed field, and a full
// receipt that lacks one.
func TestA10SchemaShareFields(t *testing.T) {
	valid := encodeOK(t, sampleReceipt())
	shared := encodeOK(t, Redact(sampleReceipt()))
	cases := map[string]struct {
		doc    []byte
		mutate func(m map[string]any)
	}{
		"share keeps started_at": {shared, func(m map[string]any) { obj(m, "run")["started_at"] = "2026-12-14T10:00:00Z" }},
		"share keeps platform":   {shared, func(m map[string]any) { obj(m, "run")["platform"] = map[string]any{"os": "linux", "arch": "amd64"} }},
		"share keeps commit":     {shared, func(m map[string]any) { obj(obj(m, "run"), "tool")["commit"] = "5623732" }},
		"share keeps bytes":      {shared, func(m map[string]any) { obj(m, "totals")["bytes"] = 1 }},
		"share keeps part size": {shared, func(m map[string]any) {
			obj(m, "source")["parts"].([]any)[0].(map[string]any)["size_bytes"] = 1
		}},
		"full lacks finished_at": {valid, func(m map[string]any) { delete(obj(m, "run"), "finished_at") }},
		"full lacks platform":    {valid, func(m map[string]any) { delete(obj(m, "run"), "platform") }},
		"full lacks bytes":       {valid, func(m map[string]any) { delete(obj(m, "totals"), "bytes") }},
		"full lacks part size": {valid, func(m map[string]any) {
			delete(obj(m, "source")["parts"].([]any)[0].(map[string]any), "size_bytes")
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(c.doc, &m); err != nil {
				t.Fatal(err)
			}
			c.mutate(m)
			b, _ := json.Marshal(m)
			if err := validateWhole(t, b); err == nil {
				t.Fatal("schema accepted it")
			}
		})
	}
}

// The schema version moved to 1.1 with the share-mode change, and to 1.2 with the reason code
// source_too_large.
func TestSchemaVersionIsMinorBump(t *testing.T) {
	if SchemaVersion != "1.2" {
		t.Fatalf("SchemaVersion %q, want 1.2", SchemaVersion)
	}
	r := sampleReceipt()
	r.Run.StartedAt = time.Time{}
	if err := Encode(&bytes.Buffer{}, r); err == nil {
		t.Fatal("a full receipt without started_at was written")
	}
}
