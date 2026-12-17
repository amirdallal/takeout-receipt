package engine

import (
	"crypto/rand"
	"fmt"

	"github.com/amirdallal/takeout-receipt/internal/receipt"
)

// countCheck is pass at 0 and warn (with detail) above, observed n against expected 0.
func countCheck(id string, n int, detail string) receipt.Check {
	c := receipt.Check{ID: id, Status: receipt.CheckPass, Observed: count(n), Expected: count(0)}
	if n > 0 {
		c.Status, c.Detail = receipt.CheckWarn, detail
	}
	return c
}

func uuid4() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
