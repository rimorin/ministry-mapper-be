package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

func decode(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The worked example in RFC 8291, Section 5 and Appendix A.
func TestEncryptMatchesRFC8291(t *testing.T) {
	asKey, err := ecdh.P256().NewPrivateKey(decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt(
		[]byte("When I grow up, I want to be a watermelon"),
		decode(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		decode(t, "BTBZMqHH6r4Tts7J_aSIgg"),
		asKey,
		decode(t, "DGv6ra1nlYgDCS1FRnbzlw"),
	)
	if err != nil {
		t.Fatal(err)
	}
	want := append(
		decode(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"),
		decode(t, "8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEsbI_0LpXMuGvnzQ")...,
	)
	if !bytes.Equal(got, want) {
		t.Errorf("encrypt =\n%s\nwant\n%s", b64.EncodeToString(got), b64.EncodeToString(want))
	}
}

func TestVAPIDTokenIsSignedForThePushService(t *testing.T) {
	private, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VAPID_PRIVATE_KEY", private)
	t.Setenv("PB_APP_URL", "https://app.example.test/")
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)

	header, err := vapid("https://web.push.apple.com/QGx?x=1", key, now)
	if err != nil {
		t.Fatal(err)
	}
	token, public, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok || public != PublicKey() {
		t.Fatalf("header = %q, want the token and public key %q", header, PublicKey())
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts", len(parts))
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(decode(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != "https://web.push.apple.com" || claims.Sub != "https://app.example.test" || claims.Exp != now.Add(12*time.Hour).Unix() {
		t.Errorf("claims = %+v", claims)
	}
	signature := decode(t, parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])
	if len(signature) != 64 || !ecdsa.Verify(&key.PublicKey, digest[:], r, s) {
		t.Error("the signature does not verify with the public key")
	}
}

func TestNotSetUpWithoutAValidKey(t *testing.T) {
	for _, value := range []string{"", "not a key", b64.EncodeToString(make([]byte, 32))} {
		t.Setenv("VAPID_PRIVATE_KEY", value)
		if Enabled() {
			t.Errorf("enabled with VAPID_PRIVATE_KEY=%q", value)
		}
	}
}
