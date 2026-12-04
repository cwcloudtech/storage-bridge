package logger

import (
	"context"
	"testing"

	"storage-bridge/internal/cid"
)

func TestNotice(t *testing.T) {
	ctx := cid.With(context.Background(), "abc")
	if got := Notice(ctx, "ERROR", "[bridge] upload failed"); got != "[ERROR] :fire: [bridge] upload failed (cid = abc)" {
		t.Errorf("got %q", got)
	}
	if got := Notice(context.Background(), "INFO", "hello"); got != "[INFO] :floppy_disk: hello" {
		t.Errorf("got %q", got)
	}
}
