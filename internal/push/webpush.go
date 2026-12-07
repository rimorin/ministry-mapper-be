package push

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// The web push protocol, built on the standard library: the message is
// encrypted for the phone (RFC 8291) and the request is signed with the
// server's key (RFC 8292), then posted to the phone's push service (RFC 8030).

const recordSize = 4096

var b64 = base64.RawURLEncoding

// GenerateKey returns a new VAPID_PRIVATE_KEY value.
func GenerateKey() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	raw, err := key.Bytes()
	return b64.EncodeToString(raw), err
}

func signingKey() (*ecdsa.PrivateKey, error) {
	raw, err := b64.DecodeString(os.Getenv("VAPID_PRIVATE_KEY"))
	if err != nil {
		return nil, err
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
}

// PublicKey is the key phones subscribe with, derived from the private key so
// the two cannot disagree. It is empty where notifications are not set up.
func PublicKey() string {
	key, err := signingKey()
	if err != nil {
		return ""
	}
	raw, err := key.PublicKey.Bytes()
	if err != nil {
		return ""
	}
	return b64.EncodeToString(raw)
}

func Enabled() bool { return PublicKey() != "" }

// encrypt seals plaintext for the phone with the aes128gcm content coding, as
// one record. asKey and salt are fresh for every message.
func encrypt(plaintext, uaPublic, authSecret []byte, asKey *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	phone, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, err
	}
	shared, err := asKey.ECDH(phone)
	if err != nil {
		return nil, err
	}
	asPublic := asKey.PublicKey().Bytes()
	keyInfo := "WebPush: info\x00" + string(uaPublic) + string(asPublic)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	var body bytes.Buffer
	body.Write(salt)
	body.Write(binary.BigEndian.AppendUint32(nil, recordSize))
	body.WriteByte(byte(len(asPublic)))
	body.Write(asPublic)
	// 0x02 marks the last (and only) record.
	return gcm.Seal(body.Bytes(), nonce, append(plaintext, 2), nil), nil
}

// vapid signs a token naming the push service's origin and the app, which the
// push service checks against the key the phone subscribed with.
func vapid(endpoint string, key *ecdsa.PrivateKey, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		// The app's address as the contact: Apple refuses one that is not an
		// https: or mailto: URL.
		"sub": strings.TrimRight(os.Getenv("PB_APP_URL"), "/"),
	})
	if err != nil {
		return "", err
	}
	unsigned := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("vapid t=%s.%s, k=%s", unsigned, b64.EncodeToString(signature), b64.EncodeToString(public)), nil
}

func post(subscription *core.Record, payload []byte, expires time.Time, key *ecdsa.PrivateKey) (*http.Response, error) {
	endpoint := subscription.GetString("endpoint")
	uaPublic, err := b64.DecodeString(subscription.GetString("p256dh"))
	if err != nil {
		return nil, err
	}
	authSecret, err := b64.DecodeString(subscription.GetString("auth"))
	if err != nil {
		return nil, err
	}
	asKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	body, err := encrypt(payload, uaPublic, authSecret, asKey, salt)
	if err != nil {
		return nil, err
	}
	authorization, err := vapid(endpoint, key, time.Now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(ttl(expires)))
	req.Header.Set("Urgency", "high")
	// No Topic header: Apple refuses a push that carries one (400 BadWebPushTopic).
	// The notification's tag still replaces an earlier one on the phone.
	return client.Do(req)
}
