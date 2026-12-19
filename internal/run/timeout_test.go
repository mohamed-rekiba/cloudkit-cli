package run

import (
	"context"
	"testing"
	"time"
)

func TestWithTimeoutZeroUsesDefault(t *testing.T) {
	ctx, cancel := WithTimeout(context.Background(), 0)
	defer cancel()
	d, ok := ctx.Deadline()
	if !ok {
		t.Fatal("no deadline")
	}
	left := time.Until(d)
	if left < 25*time.Second || left > DefaultTimeout {
		t.Errorf("deadline in %v, want about %v", left, DefaultTimeout)
	}
}

func TestWithTimeoutUsesGivenTime(t *testing.T) {
	ctx, cancel := WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, _ := ctx.Deadline()
	if left := time.Until(d); left > 5*time.Second || left < 3*time.Second {
		t.Errorf("deadline in %v, want about 5s", left)
	}
}
