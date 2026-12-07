package ipsec

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

// throwawayKeyPair returns a freshly generated PEM public (PKIX) and private
// (PKCS#8) key; nothing is persisted.
func throwawayKeyPair(t *testing.T, priv any, pub any) (string, string) {
	t.Helper()
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
}

func TestKeyPair(t *testing.T) {
	api_client := api.NewClient(api.Options{
		Uri:           os.Getenv("OPNSENSE_URI"),
		APIKey:        os.Getenv("OPNSENSE_API_KEY"),
		APISecret:     os.Getenv("OPNSENSE_API_SECRET"),
		AllowInsecure: true,
		MaxBackoff:    30,
		MinBackoff:    1,
		MaxRetries:    4,
	})
	controller := Controller{Api: api_client}
	ctx := context.Background()

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	rsaPub, rsaPriv := throwawayKeyPair(t, rsaKey, &rsaKey.PublicKey)
	ecPub, ecPriv := throwawayKeyPair(t, ecKey, &ecKey.PublicKey)

	for _, tc := range []struct {
		name, keyType, pub, priv string
	}{
		{"opnsense_go_rsa", "rsa", rsaPub, rsaPriv},
		{"opnsense_go_ecdsa", "ecdsa", ecPub, ecPriv},
	} {
		t.Run(tc.keyType, func(t *testing.T) {
			kp := &IPsecKeyPair{
				Name:       tc.name,
				Type:       api.SelectedMap(tc.keyType),
				PublicKey:  tc.pub,
				PrivateKey: tc.priv,
			}
			id, err := controller.AddIPsecKeyPair(ctx, kp)
			if err != nil {
				t.Fatalf("Failed to add IPsec key pair: %v", err)
			}
			defer func() {
				if err := controller.DeleteIPsecKeyPair(ctx, id); err != nil {
					t.Errorf("Failed to delete IPsec key pair: %v", err)
				}
			}()

			got, err := controller.GetIPsecKeyPair(ctx, id)
			if err != nil {
				t.Fatalf("Failed to get IPsec key pair: %v", err)
			}
			if got.Name != kp.Name || got.Type.String() != tc.keyType {
				t.Fatalf("round trip mismatch: %+v", got)
			}
			if strings.TrimSpace(got.PublicKey) != strings.TrimSpace(tc.pub) ||
				strings.TrimSpace(got.PrivateKey) != strings.TrimSpace(tc.priv) {
				t.Fatalf("keys changed on the round trip")
			}
			if got.KeySize == "" || got.KeyFingerprint == "" {
				t.Fatalf("core did not compute the size and fingerprint: %q %q", got.KeySize, got.KeyFingerprint)
			}

			got.Name = tc.name + "_renamed"
			if err := controller.UpdateIPsecKeyPair(ctx, id, got); err != nil {
				t.Fatalf("Failed to update IPsec key pair: %v", err)
			}
			again, err := controller.GetIPsecKeyPair(ctx, id)
			if err != nil {
				t.Fatalf("Failed to get updated IPsec key pair: %v", err)
			}
			if again.Name != tc.name+"_renamed" {
				t.Fatalf("name not updated: %q", again.Name)
			}
		})
	}
}
