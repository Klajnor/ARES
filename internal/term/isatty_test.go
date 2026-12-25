package term

import (
	"os"
	"testing"
)

func TestIsTerminalDevNullFalse(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Fatalf("IsTerminal(%s) = true, want false", os.DevNull)
	}
}

func TestIsTerminalNilAndClosedFalse(t *testing.T) {
	if IsTerminal(nil) {
		t.Fatal("IsTerminal(nil) = true, want false")
	}
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	f.Close()
	if IsTerminal(f) {
		t.Fatal("IsTerminal(closed) = true, want false")
	}
}
