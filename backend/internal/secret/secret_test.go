package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestSealOpen(t *testing.T) {
	box, err := New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ad := []byte("competition-1")
	ct, err := box.Seal([]byte("token"), ad)
	if err != nil {
		t.Fatal(err)
	}
	ct2, _ := box.Seal([]byte("token"), ad)
	if bytes.Equal(ct, ct2) || ct[0] != 0x01 {
		t.Fatal("ciphertexts must use random nonces and a version byte")
	}
	pt, err := box.Open(ct, ad)
	if err != nil || string(pt) != "token" {
		t.Fatalf("open: %q %v", pt, err)
	}
	// Moving a ciphertext to another competition fails.
	if _, err := box.Open(ct, []byte("competition-2")); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong associated data: %v", err)
	}
	ct[len(ct)-1] ^= 1
	if _, err := box.Open(ct, ad); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered ciphertext: %v", err)
	}
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	if _, err := other.Open(ct2, ad); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := New([]byte("short")); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestSealJSON(t *testing.T) {
	box, _ := New(bytes.Repeat([]byte{1}, 32))
	type creds struct {
		Token string `json:"token"`
	}
	ct, err := box.SealJSON(creds{Token: "abc"}, []byte("id"))
	if err != nil {
		t.Fatal(err)
	}
	var out creds
	if err := box.OpenJSON(ct, []byte("id"), &out); err != nil || out.Token != "abc" {
		t.Fatalf("%+v %v", out, err)
	}
}
