package apikeys

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

const (
	cffiPlain = "lhk_abcdefghABCDEFGH0123456789abcdef"
	cffiHash  = "$argon2id$v=19$m=65536,t=3,p=4$wJhLMZy1vtSB/lbTC5g7ww$haxEkXHsj2Z2mb6dkWMP25g84lVzP989NYzbYOomT4s"
)

func TestVerifyAcceptsArgon2CffiHash(t *testing.T) {
	ok, err := verifyKey(cffiHash, cffiPlain)
	if err != nil || !ok {
		t.Fatalf("verifyKey(cffi hash) = %v, %v; want true, nil", ok, err)
	}

	tampered := cffiHash[:len(cffiHash)-1] + "A"
	ok, err = verifyKey(tampered, cffiPlain)
	if err != nil || ok {
		t.Fatalf("verifyKey(tampered hash) = %v, %v; want false, nil", ok, err)
	}

	ok, err = verifyKey(cffiHash, cffiPlain+"x")
	if err != nil || ok {
		t.Fatalf("verifyKey(wrong plain) = %v, %v; want false, nil", ok, err)
	}
}

func TestVerifyUsesParametersFromTheEncodedHash(t *testing.T) {
	salt := []byte("0123456789abcdef")
	for _, keyLen := range []uint32{16, 32, 64} {
		sum := argon2.IDKey([]byte("secret"), salt, 2, 1024, 2, keyLen)
		enc := fmt.Sprintf("$argon2id$v=19$m=1024,t=2,p=2$%s$%s",
			base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(sum))

		ok, err := verifyKey(enc, "secret")
		if err != nil || !ok {
			t.Fatalf("key length %d: verifyKey = %v, %v; want true, nil", keyLen, ok, err)
		}
		ok, err = verifyKey(enc, "Secret")
		if err != nil || ok {
			t.Fatalf("key length %d, wrong plain: verifyKey = %v, %v; want false, nil", keyLen, ok, err)
		}
	}
}

func TestHashRoundTrip(t *testing.T) {
	enc, err := hashKey(cffiPlain)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := verifyKey(enc, cffiPlain)
	if err != nil || !ok {
		t.Fatalf("verifyKey(own hash) = %v, %v; want true, nil", ok, err)
	}
	ok, err = verifyKey(enc, cffiPlain+"x")
	if err != nil || ok {
		t.Fatalf("verifyKey(own hash, wrong plain) = %v, %v; want false, nil", ok, err)
	}
	other, err := hashKey(cffiPlain)
	if err != nil {
		t.Fatal(err)
	}
	if other == enc {
		t.Fatal("two hashes of the same key are identical; salt is not random")
	}
}

func TestHashFormat(t *testing.T) {
	enc, err := hashKey(cffiPlain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=65536,t=3,p=4$") || !strings.HasPrefix(enc, wantHashPrefix) {
		t.Fatalf("hash %q lacks prefix %q", enc, wantHashPrefix)
	}
	parts := strings.Split(enc[len(wantHashPrefix):], "$")
	if len(parts) != 2 {
		t.Fatalf("hash %q: want salt and hash after the parameters", enc)
	}
	if len(parts[0]) != 22 || len(parts[1]) != 43 {
		t.Fatalf("salt %q (%d chars), hash %q (%d chars); want 22 and 43 (16 and 32 bytes, unpadded)",
			parts[0], len(parts[0]), parts[1], len(parts[1]))
	}
	if strings.Contains(parts[0]+parts[1], "=") {
		t.Fatalf("salt and hash in %q are padded", enc)
	}
}

func encodeHash(memory, iterations, threads, saltLen, sumLen int) string {
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", memory, iterations, threads,
		base64.RawStdEncoding.EncodeToString(make([]byte, saltLen)),
		base64.RawStdEncoding.EncodeToString(make([]byte, sumLen)))
}

func TestParseHashAcceptsTheLimits(t *testing.T) {
	memory, iterations, threads, salt, sum, err := parseHash(encodeHash(1<<20, 16, 255, 1024, 1024))
	if err != nil {
		t.Fatal(err)
	}
	if memory != 1<<20 || iterations != 16 || threads != 255 || len(salt) != 1024 || len(sum) != 1024 {
		t.Fatalf("parsed m=%d t=%d p=%d salt=%d digest=%d", memory, iterations, threads, len(salt), len(sum))
	}
}

func TestParseHashRejectsValuesAboveTheLimits(t *testing.T) {
	for name, enc := range map[string]string{
		"memory above 1 GiB":      encodeHash(1<<20+1, 3, 4, 16, 32),
		"iterations above 16":     encodeHash(65536, 17, 4, 16, 32),
		"digest above 1024 bytes": encodeHash(65536, 3, 4, 16, 1025),
		"salt above 1024 bytes":   encodeHash(65536, 3, 4, 1025, 32),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, _, _, err := parseHash(enc); !errors.Is(err, errInvalidHash) {
				t.Fatalf("parseHash error = %v, want errInvalidHash", err)
			}
		})
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for name, enc := range map[string]string{
		"empty":           "",
		"not phc":         "plaintext",
		"argon2i":         strings.Replace(cffiHash, "argon2id", "argon2i", 1),
		"bcrypt":          "$2b$12$abcdefghijklmnopqrstuuabcdefghijklmnopqrstuvwxyz01234",
		"old version":     strings.Replace(cffiHash, "v=19", "v=16", 1),
		"missing hash":    cffiHash[:strings.LastIndex(cffiHash, "$")],
		"bad parameters":  strings.Replace(cffiHash, "m=65536,t=3,p=4", "m=x,t=3,p=4", 1),
		"zero iterations": strings.Replace(cffiHash, "t=3", "t=0", 1),
		"zero threads":    strings.Replace(cffiHash, "p=4", "p=0", 1),
		"threads > 255":   strings.Replace(cffiHash, "p=4", "p=256", 1),
		"bad salt":        strings.Replace(cffiHash, "wJhLMZy1vtSB/lbTC5g7ww", "!!!", 1),
		"bad hash":        cffiHash[:len(cffiHash)-3] + "!!!",
	} {
		t.Run(name, func(t *testing.T) {
			ok, err := verifyKey(enc, cffiPlain)
			if err == nil || ok {
				t.Fatalf("verifyKey(%q) = %v, %v; want false and an error", enc, ok, err)
			}
		})
	}
}
