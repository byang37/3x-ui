//go:build !linux

package mieru

import (
	"errors"
	"testing"
)

func TestDefaultManagerRejectsLocalMieruOutsideLinux(t *testing.T) {
	manager := NewManager()
	err := manager.Ensure(managerTestConfig(9299, "unsupported", []User{{Name: "alice", Password: "secret"}}))
	if !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("error = %v, want ErrUnsupportedPlatform", err)
	}
}
