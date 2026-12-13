package main

import (
	"strings"
	"testing"
)

func TestReadLaunchKey(t *testing.T) {
	good := strings.Repeat("A", 43) // 32 zero bytes, unpadded base64url
	if k, err := readLaunchKey(strings.NewReader(good + "\n")); err != nil || len(k) != 32 {
		t.Fatalf("%v %d", err, len(k))
	}
	if _, err := readLaunchKey(strings.NewReader(good)); err != nil {
		t.Fatalf("EOF without newline: %v", err)
	}
	for _, bad := range []string{"", "\n", "short\n", strings.Repeat("A", 44) + "=\n", strings.Repeat("A", 200) + "\n"} {
		if _, err := readLaunchKey(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
