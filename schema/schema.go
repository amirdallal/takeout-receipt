// Package schema embeds the receipt JSON Schema, so the binary validates every receipt against
// exactly the file that is published in this repository.
//
// The normative text is docs/RECEIPT-SPEC.md and docs/RECEIPT-CODES.md.
package schema

import _ "embed"

// ReceiptV1ID is the $id of the version 1 receipt schema.
const ReceiptV1ID = "https://github.com/amirdallal/takeout-receipt/schema/receipt.v1.json"

// ReceiptV1 is the JSON Schema (draft 2020-12) for version 1.x receipts.
//
//go:embed receipt.v1.json
var ReceiptV1 []byte
