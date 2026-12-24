package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestPasswordLengthBoundary(t *testing.T) {
	if _, err := HashPassword("abcdefghijk"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("11 characters: got %v, want ErrPasswordTooShort", err)
	}
	if _, err := HashPassword("abcdefghijkl"); err != nil {
		t.Fatalf("12 characters: %v", err)
	}
	// Length is counted in characters, not bytes.
	if _, err := HashPassword("가나다라"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("4 Korean characters (12 bytes): got %v", err)
	}
}

func TestPasswordHashIsArgon2idAndVerifies(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("hash %q is not Argon2id", hash)
	}
	if !VerifyPassword(hash, "correct horse battery") {
		t.Fatal("the right password was refused")
	}
	if VerifyPassword(hash, "correct horse batterz") {
		t.Fatal("a wrong password was accepted")
	}
	again, _ := HashPassword("correct horse battery")
	if again == hash {
		t.Fatal("two hashes of one password are equal: the salt is missing")
	}
	if VerifyPassword("", "") || VerifyPassword("$argon2id$v=19$broken", "x") {
		t.Fatal("a broken hash verified")
	}
}
