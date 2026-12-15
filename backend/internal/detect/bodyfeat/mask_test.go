package bodyfeat

import (
	"strings"
	"testing"
)

func TestMaskAndTruncate(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.dBjftJeZ4CVP"
	raw := `{"password":"secret","email":"ada@example.com","card":"4111 1111 1111 1111","ssn":"123-45-6789","token":"` + jwt + `"} authorization: Bearer abc session ` + jwt
	got := Prepare(raw)
	if got.Truncated {
		t.Fatal("short payload should not be truncated")
	}
	if len(got.Text) > MaxPayloadBytes {
		t.Fatalf("len=%d", len(got.Text))
	}
	for _, leak := range []string{"secret", "ada@example.com", "4111", "123-45-6789", jwt, "abc"} {
		if strings.Contains(got.Text, leak) {
			t.Fatalf("stored %q in %s", leak, got.Text)
		}
	}
	if !strings.Contains(got.Text, "[email]") || !strings.Contains(got.Text, "[card]") || !strings.Contains(got.Text, "[jwt]") || !strings.Contains(got.Text, "[redacted]") {
		t.Fatalf("%s", got.Text)
	}

	large := "union select " + strings.Repeat("A", MaxPayloadBytes)
	wide := Prepare(large)
	if !wide.Truncated {
		t.Fatal("expected truncation")
	}
	if len(wide.Text) > MaxPayloadBytes {
		t.Fatalf("truncated len=%d", len(wide.Text))
	}
	if !strings.Contains(wide.Text, "union select") {
		t.Fatal("prefix should survive truncation")
	}
}
