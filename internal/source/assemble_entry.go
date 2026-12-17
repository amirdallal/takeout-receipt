package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

func asEntryError(e Entry, err error) *EntryError {
	var ee *EntryError
	if errors.As(err, &ee) {
		return ee
	}
	if errors.Is(err, errTooLarge) {
		return &EntryError{Path: e.Path, Reason: ReasonTooLarge, Err: err}
	}
	return &EntryError{Path: e.Path, Reason: ReasonUnreadable, Err: err}
}

func digestEntry(ctx context.Context, e Entry) (string, error) {
	rc, err := e.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, ctxReader{ctx, rc}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ctxReader stops a copy at the next read once ctx is done, so a long entry does not hold a
// cancelled run (A-19).
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
