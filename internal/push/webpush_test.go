package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"math/big"
	"strings"
	"testing"
	"time"
)

// Decrypt the body the way a browser does (RFC 8291), from its private key.
func TestEncryptRoundTrip(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	rand.Read(auth)
	sub := WamSubscription{Endpoint: "https://web.push.apple.com/x", P256dh: wamB64.EncodeToString(ua.PublicKey().Bytes()), Auth: wamB64.EncodeToString(auth)}
	if err := WamCheck(sub); err != nil {
		t.Fatal(err)
	}
	body, err := wamEncrypt(sub, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	salt, rs, idLen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	asPub, sealed := body[21:21+idLen], body[21+idLen:]
	if rs != 4096 || idLen != 65 {
		t.Fatalf("header: rs=%d idlen=%d", rs, idLen)
	}
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ua.ECDH(as)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(ua.PublicKey().Bytes())+string(asPub), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "hello\x02" {
		t.Fatalf("got %q", plain)
	}
}

func TestVAPIDSignature(t *testing.T) {
	stored, err := WamNewKey()
	if err != nil {
		t.Fatal(err)
	}
	k, err := WamParseKey(stored)
	if err != nil {
		t.Fatal(err)
	}
	h, err := k.wamVAPID("https://fcm.googleapis.com/fcm/send/abc", "https://wa.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	jwt := strings.TrimSuffix(strings.TrimPrefix(h, "vapid t="), ", k="+k.Public)
	p := strings.Split(jwt, ".")
	sig, _ := wamB64.DecodeString(p[2])
	sum := sha256.Sum256([]byte(p[0] + "." + p[1]))
	if !ecdsa.Verify(&k.sign.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("bad signature")
	}
	claims, _ := wamB64.DecodeString(p[1])
	if !strings.Contains(string(claims), `"aud":"https://fcm.googleapis.com"`) {
		t.Fatalf("claims %s", claims)
	}
}

func TestCheckRejectsOtherHosts(t *testing.T) {
	for _, e := range []string{"http://fcm.googleapis.com/x", "https://localhost/x", "https://evil.com/x", "https://fcm.googleapis.com:8443/x", "https://push.apple.com.evil.com/x"} {
		if WamCheck(WamSubscription{Endpoint: e}) == nil {
			t.Errorf("%s accepted", e)
		}
	}
}
