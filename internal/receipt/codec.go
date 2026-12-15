package receipt

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/amirdallal/takeout-receipt/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// compiled holds the schema compiled once per process: the whole document (used for the
// envelope) and the two row definitions.
type compiled struct {
	root, item, itemShared *jsonschema.Schema
}

var schemas = sync.OnceValues(func() (*compiled, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.ReceiptV1))
	if err != nil {
		return nil, fmt.Errorf("receipt: parse embedded schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource(schema.ReceiptV1ID, doc); err != nil {
		return nil, fmt.Errorf("receipt: load embedded schema: %w", err)
	}
	var out compiled
	for _, s := range []struct {
		dst **jsonschema.Schema
		ref string
	}{{&out.root, ""}, {&out.item, "#/$defs/item"}, {&out.itemShared, "#/$defs/item_shared"}} {
		if *s.dst, err = c.Compile(schema.ReceiptV1ID + s.ref); err != nil {
			return nil, fmt.Errorf("receipt: compile schema%s: %w", s.ref, err)
		}
	}
	return &out, nil
})

// validateJSON validates one encoded JSON value against sch.
func validateJSON(sch *jsonschema.Schema, b []byte, what string) error {
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalid, what, err)
	}
	if err := sch.Validate(inst); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalid, what, err)
	}
	return nil
}

// Encode validates r and writes it as JSON to w. It checks the invariants (Validate), the
// envelope against the schema, and every item row against $defs/item (or $defs/item_shared for
// a redacted receipt), one row at a time. Nothing is written unless all of it passes: a receipt
// that breaks the contract cannot be produced.
func Encode(w io.Writer, r *Receipt) error {
	sc, err := schemas()
	if err != nil {
		return err
	}
	if err := Validate(r); err != nil {
		return err
	}
	env := *r
	env.Items = []Item{}
	if env.Checks == nil {
		env.Checks = []Check{}
	}
	var wire any = env
	if r.Run.Redaction == RedactionShare {
		// A shareable copy has its own wire shape: no run times, platform, commit or sizes.
		wire = shareWire(&env)
	}
	envJSON, err := json.Marshal(wire)
	if err != nil {
		return fmt.Errorf("receipt: encode: %w", err)
	}
	if err := validateJSON(sc.root, envJSON, "envelope"); err != nil {
		return err
	}
	rowSchema := sc.item
	if r.Run.Redaction == RedactionShare {
		rowSchema = sc.itemShared
	}
	// First pass: validate every row. Second pass: write. Holding one row at a time keeps
	// validation memory independent of the number of items.
	for i := range r.Items {
		b, err := json.Marshal(r.Items[i])
		if err != nil {
			return fmt.Errorf("receipt: encode item %d: %w", i, err)
		}
		if err := validateJSON(rowSchema, b, "item "+r.Items[i].ID); err != nil {
			return err
		}
	}
	const tail = `"items":[]}`
	prefix, ok := strings.CutSuffix(string(envJSON), tail)
	if !ok {
		return fmt.Errorf("receipt: encode: items is not the last key")
	}
	bw := bufio.NewWriter(w)
	bw.WriteString(prefix)
	bw.WriteString(`"items":[`)
	for i := range r.Items {
		if i > 0 {
			bw.WriteByte(',')
		}
		b, err := json.Marshal(r.Items[i])
		if err != nil {
			return fmt.Errorf("receipt: encode item %d: %w", i, err)
		}
		bw.Write(b)
	}
	bw.WriteString("]}\n")
	return bw.Flush()
}

// Decode reads a receipt. It is tolerant, as consumers must be (docs/RECEIPT-SPEC.md §10): it
// checks the format and the major version and ignores fields it does not know. It refuses
// anything after the receipt but white space, so two documents cannot pass as one. It does not
// check that the derived fields agree with the rows: Recheck does that.
func Decode(rd io.Reader) (*Receipt, error) {
	var r Receipt
	dec := json.NewDecoder(rd)
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("receipt: decode: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("receipt: decode: data after the receipt")
	}
	if r.Format != Format {
		return nil, fmt.Errorf("receipt: decode: format %q is not %q", r.Format, Format)
	}
	if !strings.HasPrefix(r.SchemaVersion, "1.") {
		return nil, fmt.Errorf("receipt: decode: schema version %q is not 1.x", r.SchemaVersion)
	}
	return &r, nil
}
