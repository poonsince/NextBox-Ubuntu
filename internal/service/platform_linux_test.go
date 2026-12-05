package service

import (
	"context"
	"testing"
)

func TestUnavailableLinuxServiceFailsClosed(t *testing.T) {
	if _, err := StartCore(context.Background(), []byte(`{}`), nil, func(string) {}); err == nil {
		t.Fatal("unavailable service must not report a started core")
	}
}
