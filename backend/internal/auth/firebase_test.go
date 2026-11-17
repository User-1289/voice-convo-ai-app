package auth

import (
	"context"
	"testing"
)

func TestVerifierRejectsBadToken(t *testing.T) {
	v, err := NewVerifier(context.Background(), "test-project")
	if err != nil {
		t.Fatalf("NewVerifier without credentials: %v", err)
	}
	if _, err := v.UserID(context.Background(), "not-a-token"); err == nil {
		t.Fatal("expected an error for a malformed token")
	}
}
