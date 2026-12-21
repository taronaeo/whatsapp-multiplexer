// Package push sends Web Push notifications (RFC 8030), with the payload
// encrypted for the browser (RFC 8291) and the server identified by VAPID
// (RFC 8292). The push services of Apple, Google and Mozilla only relay bytes
// they cannot read.
package push

import (
	"bytes"
	"context"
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
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var wamB64 = base64.RawURLEncoding

// WamSubscription is what a browser hands out when it subscribes.
type WamSubscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// ErrGone means the browser dropped the subscription; forget it.
var ErrGone = errors.New("push subscription gone")

// WamCheck rejects subscriptions that are malformed or point somewhere other
// than a browser vendor's push service: we POST to the endpoint, so it must not
// be a way to make the server call arbitrary hosts.
func WamCheck(s WamSubscription) error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.User != nil || len(s.Endpoint) > 2048 {
		return errors.New("invalid push endpoint")
	}
	host := u.Hostname()
	ok := host == "fcm.googleapis.com"
	for _, suffix := range []string{".push.apple.com", ".push.services.mozilla.com", ".notify.windows.com"} {
		ok = ok || strings.HasSuffix(host, suffix)
	}
	if !ok {
		return errors.New("unknown push service")
	}
	pub, err := wamB64.DecodeString(strings.TrimRight(s.P256dh, "="))
	if err == nil {
		_, err = ecdh.P256().NewPublicKey(pub)
	}
	auth, aerr := wamB64.DecodeString(strings.TrimRight(s.Auth, "="))
	if err != nil || aerr != nil || len(auth) != 16 {
		return errors.New("invalid push keys")
	}
	return nil
}

// WamNewKey makes a VAPID private key, in the form it is stored.
func WamNewKey() (string, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return wamB64.EncodeToString(k.Bytes()), nil
}

// WamKey is the server's VAPID identity.
type WamKey struct {
	Public string // uncompressed point, base64url: the browser's applicationServerKey
	sign   *ecdsa.PrivateKey
}

// WamParseKey loads a key made by WamNewKey.
func WamParseKey(stored string) (*WamKey, error) {
	raw, err := wamB64.DecodeString(stored)
	if err != nil {
		return nil, err
	}
	sign, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, err
	}
	pub, err := sign.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &WamKey{Public: wamB64.EncodeToString(pub), sign: sign}, nil
}

// wamVAPID builds the Authorization header for one push service.
func (k *WamKey) wamVAPID(endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	unsigned := wamB64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + wamB64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, k.sign, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + unsigned + "." + wamB64.EncodeToString(sig) + ", k=" + k.Public, nil
}

// wamEncrypt produces an aes128gcm body (RFC 8188) holding one record.
func wamEncrypt(sub WamSubscription, payload []byte) ([]byte, error) {
	uaPub, err := wamB64.DecodeString(strings.TrimRight(sub.P256dh, "="))
	if err != nil {
		return nil, err
	}
	auth, err := wamB64.DecodeString(strings.TrimRight(sub.Auth, "="))
	if err != nil {
		return nil, err
	}
	ua, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(uaPub)+string(asPub), 32)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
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
	// Header: salt, record size, key id length, our public key.
	body := append([]byte{}, salt...)
	body = binary.BigEndian.AppendUint32(body, 4096)
	body = append(body, byte(len(asPub)))
	body = append(body, asPub...)
	// 0x02 marks the last record.
	return gcm.Seal(body, nonce, append(bytes.Clone(payload), 2), nil), nil
}

// WamSend delivers one notification.
func WamSend(ctx context.Context, client *http.Client, key *WamKey, subject string, sub WamSubscription, payload []byte) error {
	body, err := wamEncrypt(sub, payload)
	if err != nil {
		return err
	}
	authz, err := key.wamVAPID(sub.Endpoint, subject, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", authz)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 300:
		return errors.New("push service said " + res.Status)
	}
	return nil
}
