// Copyright 2026 Intrinsic Innovation LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package credential

import (
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const testClientID = "sa-9m4e2mr0ui3e8a215n4g"

// allowAccount lets cmp compare the embedded account struct.
var allowAccount = cmp.AllowUnexported(Credential{}, Metadata{})

func TestNew(t *testing.T) {
	got := New("accounts-dev.intrinsic.ai", testClientID, "pem")
	want := &Credential{
		Type: "intrinsic_service_account",
		account: account{
			ClientID: testClientID,
			Audience: "https://accounts-dev.intrinsic.ai",
		},
		TokenURI:   "https://accounts-dev.intrinsic.ai/oauth2/v1/token",
		PrivateKey: "pem",
	}
	if diff := cmp.Diff(want, got, allowAccount); diff != "" {
		t.Errorf("New() returned unexpected diff (-want +got):\n%s", diff)
	}
}

func TestCredentialJSON(t *testing.T) {
	// The embedded account fields are promoted, so the file format is flat.
	b, err := json.Marshal(New("accounts-dev.intrinsic.ai", testClientID, "pem"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"type":        "intrinsic_service_account",
		"client_id":   testClientID,
		"audience":    "https://accounts-dev.intrinsic.ai",
		"token_uri":   "https://accounts-dev.intrinsic.ai/oauth2/v1/token",
		"private_key": "pem",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("json.Marshal(Credential) returned unexpected diff (-want +got):\n%s", diff)
	}
}

func TestStringRedactsPrivateKey(t *testing.T) {
	c := newTestCredential(t)
	for _, s := range []string{
		c.String(),
		fmt.Sprintf("%v", c),
		fmt.Sprintf("%+v", c),
		fmt.Sprintf("%#v", c),
		fmt.Sprintf("%v", *c),
		fmt.Sprintf("%#v", *c),
	} {
		if strings.Contains(s, "PRIVATE KEY") {
			t.Errorf("formatted Credential contains the private key: %s", s)
		}
		if !strings.Contains(s, testClientID) || !strings.Contains(s, "<redacted>") {
			t.Errorf("formatted Credential = %s, want it to contain the client ID and <redacted>", s)
		}
	}
	// Redacting doesn't change the Credential.
	if !strings.Contains(c.PrivateKey, "PRIVATE KEY") {
		t.Errorf("String() modified the private key")
	}
}

func TestGenerateKeyRoundTrip(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey() failed: %v", err)
	}
	if key.Curve != elliptic.P384() {
		t.Errorf("GenerateKey() curve = %v, want P-384", key.Curve.Params().Name)
	}
	privPEM, err := EncodePrivateKey(key)
	if err != nil {
		t.Fatalf("EncodePrivateKey() failed: %v", err)
	}
	signer, err := ParsePrivateKey(privPEM)
	if err != nil {
		t.Fatalf("ParsePrivateKey() failed: %v", err)
	}
	if !key.Equal(signer) {
		t.Errorf("ParsePrivateKey(EncodePrivateKey(key)) != key")
	}

	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatalf("EncodePublicKey() failed: %v", err)
	}
	path := writeTemp(t, "key.pub", pubPEM, 0644)
	got, err := ReadPublicKey(path)
	if err != nil {
		t.Fatalf("ReadPublicKey() failed: %v", err)
	}
	if got != pubPEM {
		t.Errorf("ReadPublicKey() = %q, want %q", got, pubPEM)
	}
}

func TestReadPublicKeyAcceptsRSA(t *testing.T) {
	// The server decides which keys are strong enough, so the client accepts
	// any key it can parse.
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPublicKey(writeTemp(t, "key.pub", pubPEM, 0644)); err != nil {
		t.Errorf("ReadPublicKey() failed: %v", err)
	}
}

func TestReadPublicKeyErrors(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	privPEM, err := EncodePrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "private key", content: privPEM},
		{name: "public key followed by private key", content: pubPEM + privPEM},
		{name: "public key followed by text", content: pubPEM + "trailing text\n"},
		{name: "garbage", content: "not a key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadPublicKey(writeTemp(t, "key.pub", tc.content, 0644)); err == nil {
				t.Errorf("ReadPublicKey() succeeded, want error")
			}
		})
	}
}

func TestReadPublicKeyAllowsTrailingNewlines(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadPublicKey(writeTemp(t, "key.pub", pubPEM+"\n\n", 0644))
	if err != nil {
		t.Fatalf("ReadPublicKey() failed: %v", err)
	}
	if got != pubPEM {
		t.Errorf("ReadPublicKey() = %q, want %q", got, pubPEM)
	}
}

func TestParsePrivateKeyRejectsGarbage(t *testing.T) {
	if _, err := ParsePrivateKey("not a key"); err == nil {
		t.Errorf("ParsePrivateKey(garbage) succeeded, want error")
	}
}

func newTestCredential(t *testing.T) *Credential {
	t.Helper()
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	privPEM, err := EncodePrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return New("accounts.intrinsic.ai", testClientID, privPEM)
}

func writeTemp(t *testing.T, name, content string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	// Undo the umask.
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWriteAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credential.json")
	want := newTestCredential(t)
	if err := Write(path, want); err != nil {
		t.Fatalf("Write() failed: %v", err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := fi.Mode().Perm(); mode != 0600 {
		t.Errorf("Write() created file with mode %o, want 600", mode)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if diff := cmp.Diff(want, got, allowAccount); diff != "" {
		t.Errorf("Load() returned unexpected diff (-want +got):\n%s", diff)
	}
}

func TestWriteRefusesToOverwrite(t *testing.T) {
	path := writeTemp(t, "credential.json", "precious", 0600)
	if err := Write(path, newTestCredential(t)); err == nil {
		t.Errorf("Write(existing file) succeeded, want error")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "precious" {
		t.Errorf("Write() overwrote existing file")
	}
}

func TestWriteFailsInReadOnlyDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0700) })
	if err := Write(filepath.Join(dir, "credential.json"), newTestCredential(t)); err == nil {
		// Running as root ignores the directory mode.
		if os.Geteuid() != 0 {
			t.Errorf("Write() in read-only directory succeeded, want error")
		}
	}
}

func writeCredential(t *testing.T, c *Credential) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credential.json")
	if err := Write(path, c); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadWithoutPrivateKey(t *testing.T) {
	want := New("accounts.intrinsic.ai", testClientID, "")
	path := writeCredential(t, want)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private_key") {
		t.Errorf("Write() wrote an empty private_key: %s", b)
	}
	// Without a private key, the file mode doesn't matter.
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if diff := cmp.Diff(want, got, allowAccount); diff != "" {
		t.Errorf("Load() returned unexpected diff (-want +got):\n%s", diff)
	}
}

func TestLoadRejectsReadableByOthers(t *testing.T) {
	path := writeCredential(t, newTestCredential(t))
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("Load() = %v, want error suggesting chmod 600", err)
	}
}

func TestLoadErrors(t *testing.T) {
	valid := func(c *Credential) {}
	tests := []struct {
		name    string
		content string
		modify  func(*Credential)
		wantErr string
	}{
		{name: "not json", content: "not json", wantErr: "failed to parse"},
		{name: "wrong type", modify: func(c *Credential) { c.Type = "service_account" }, wantErr: `want "intrinsic_service_account"`},
		{name: "missing audience", modify: func(c *Credential) { c.Audience = "" }, wantErr: `missing "audience"`},
		{name: "missing token_uri", modify: func(c *Credential) { c.TokenURI = "" }, wantErr: `missing "token_uri"`},
		{name: "bad client_id", modify: func(c *Credential) { c.ClientID = "sa-123/keys/k" }, wantErr: "invalid service account ID"},
		{name: "client_id email", modify: func(c *Credential) { c.ClientID = testClientID + "@example.com" }, wantErr: "invalid service account ID"},
		{name: "http token_uri", modify: func(c *Credential) { c.TokenURI = "http://accounts.intrinsic.ai/oauth2/v1/token" }, wantErr: "want an https:// URL"},
		{name: "http audience", modify: func(c *Credential) { c.Audience = "http://accounts.intrinsic.ai" }, wantErr: "want an https:// URL"},
		{name: "audience with path", modify: func(c *Credential) { c.Audience = "https://accounts.intrinsic.ai/oauth2" }, wantErr: "want https://<domain>"},
		{name: "audience with uppercase scheme", modify: func(c *Credential) { c.Audience = "HTTPS://accounts.intrinsic.ai" }, wantErr: "want https://<domain>"},
		{name: "audience with uppercase host", modify: func(c *Credential) { c.Audience = "https://ACCOUNTS.intrinsic.ai" }, wantErr: "want https://<domain>"},
		{name: "audience with user info", modify: func(c *Credential) { c.Audience = "https://user@accounts.intrinsic.ai" }, wantErr: "without user info"},
		{name: "audience with empty query", modify: func(c *Credential) { c.Audience = "https://accounts.intrinsic.ai?" }, wantErr: "want https://<domain>"},
		{name: "audience with fragment", modify: func(c *Credential) { c.Audience = "https://accounts.intrinsic.ai#frag" }, wantErr: "without user info or fragment"},
		{name: "token_uri with user info", modify: func(c *Credential) { c.TokenURI = "https://attacker@accounts.intrinsic.ai/oauth2/v1/token" }, wantErr: "without user info"},
		{name: "token_uri with fragment", modify: func(c *Credential) { c.TokenURI = "https://accounts.intrinsic.ai/oauth2/v1/token#frag" }, wantErr: "without user info or fragment"},
		{name: "token_uri on another host", modify: func(c *Credential) { c.TokenURI = "https://evil.example.com/oauth2/v1/token" }, wantErr: "doesn't match audience host"},
		{name: "bad private key", modify: func(c *Credential) { c.PrivateKey = "nope" }, wantErr: "PKCS #8"},
		{name: "valid", modify: valid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var path string
			if tc.modify != nil {
				c := newTestCredential(t)
				tc.modify(c)
				path = writeCredential(t, c)
			} else {
				path = writeTemp(t, "credential.json", tc.content, 0600)
			}
			_, err := Load(path)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("Load() = %v, want success", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Load() = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestNewID(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatalf("NewID() failed: %v", err)
		}
		if err := ValidateID(id); err != nil {
			t.Errorf("ValidateID(NewID()) = %v, want success", err)
		}
		if seen[id] {
			t.Errorf("NewID() returned %q twice", id)
		}
		seen[id] = true
	}
}

func TestValidateID(t *testing.T) {
	for _, id := range []string{testClientID, "sa-00000000000000000000", "sa-vvvvvvvvvvvvvvvvvvvv"} {
		if err := ValidateID(id); err != nil {
			t.Errorf("ValidateID(%q) = %v, want success", id, err)
		}
	}
	for _, id := range []string{
		"",
		"sa-",
		"9m4e2mr0ui3e8a215n4g",
		"sa-9m4e2mr0ui3e8a215n4",   // too short
		"sa-9m4e2mr0ui3e8a215n4gg", // too long
		"sa-9m4e2mr0ui3e8a215n4w",  // w is not base32hex
		"sa-9M4E2MR0UI3E8A215N4G",  // uppercase
		testClientID + "/keys/k",
	} {
		if err := ValidateID(id); err == nil {
			t.Errorf("ValidateID(%q) succeeded, want error", id)
		}
	}
}

func newTestPublicKey(t *testing.T) string {
	t.Helper()
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	return pubPEM
}

func TestNewMetadata(t *testing.T) {
	got := NewMetadata("accounts-dev.intrinsic.ai", testClientID, "pem")
	want := &Metadata{
		Type: "intrinsic_service_account_metadata",
		account: account{
			ClientID: testClientID,
			Audience: "https://accounts-dev.intrinsic.ai",
		},
		PublicKey: "pem",
	}
	if diff := cmp.Diff(want, got, allowAccount); diff != "" {
		t.Errorf("NewMetadata() returned unexpected diff (-want +got):\n%s", diff)
	}
	if got, want := got.AccountsDomain(), "accounts-dev.intrinsic.ai"; got != want {
		t.Errorf("AccountsDomain() = %q, want %q", got, want)
	}
}

func TestWriteAndLoadMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serviceaccount.json")
	want := NewMetadata("accounts.intrinsic.ai", testClientID, newTestPublicKey(t))
	if err := WriteMetadata(path, want); err != nil {
		t.Fatalf("WriteMetadata() failed: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// The metadata file has no secrets, so it doesn't need to be private. The
	// umask may remove permissions, but never add them.
	if mode := fi.Mode().Perm(); mode&^0644 != 0 {
		t.Errorf("WriteMetadata() created file with mode %o, want at most 644", mode)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "PRIVATE KEY") {
		t.Errorf("WriteMetadata() wrote a private key: %s", b)
	}
	got, err := LoadMetadata(path)
	if err != nil {
		t.Fatalf("LoadMetadata() failed: %v", err)
	}
	if diff := cmp.Diff(want, got, allowAccount); diff != "" {
		t.Errorf("LoadMetadata() returned unexpected diff (-want +got):\n%s", diff)
	}
}

func TestWriteMetadataRefusesToOverwrite(t *testing.T) {
	path := writeTemp(t, "serviceaccount.json", "precious", 0644)
	m := NewMetadata("accounts.intrinsic.ai", testClientID, newTestPublicKey(t))
	if err := WriteMetadata(path, m); err == nil {
		t.Errorf("WriteMetadata(existing file) succeeded, want error")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "precious" {
		t.Errorf("WriteMetadata() overwrote existing file")
	}
}

func TestWriteMetadataRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serviceaccount.json")
	m := NewMetadata("accounts.intrinsic.ai", "sa-bad", newTestPublicKey(t))
	if err := WriteMetadata(path, m); err == nil {
		t.Errorf("WriteMetadata(invalid) succeeded, want error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("WriteMetadata(invalid) created the file: %v", err)
	}
}

func TestLoadMetadataErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		modify  func(*Metadata)
		wantErr string
	}{
		{name: "not json", content: "not json", wantErr: "failed to parse"},
		{name: "credential file", modify: func(m *Metadata) { m.Type = "intrinsic_service_account" }, wantErr: `want "intrinsic_service_account_metadata"`},
		{name: "missing audience", modify: func(m *Metadata) { m.Audience = "" }, wantErr: `missing "audience"`},
		{name: "missing public_key", modify: func(m *Metadata) { m.PublicKey = "" }, wantErr: `missing "public_key"`},
		{name: "bad client_id", modify: func(m *Metadata) { m.ClientID = "sa-123/keys/k" }, wantErr: "invalid service account ID"},
		{name: "http audience", modify: func(m *Metadata) { m.Audience = "http://accounts.intrinsic.ai" }, wantErr: "want an https:// URL"},
		{name: "audience with path", modify: func(m *Metadata) { m.Audience = "https://accounts.intrinsic.ai/oauth2/v1/token" }, wantErr: "want https://<domain>"},
		{name: "audience with uppercase scheme", modify: func(m *Metadata) { m.Audience = "HTTPS://accounts.intrinsic.ai" }, wantErr: "want https://<domain>"},
		{name: "audience with user info", modify: func(m *Metadata) { m.Audience = "https://user@accounts.intrinsic.ai" }, wantErr: "without user info"},
		{name: "audience with empty query", modify: func(m *Metadata) { m.Audience = "https://accounts.intrinsic.ai?" }, wantErr: "want https://<domain>"},
		{name: "audience with fragment", modify: func(m *Metadata) { m.Audience = "https://accounts.intrinsic.ai#frag" }, wantErr: "without user info or fragment"},
		{name: "bad public key", modify: func(m *Metadata) { m.PublicKey = "nope" }, wantErr: "PKIX"},
		{name: "valid", modify: func(m *Metadata) {}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.content
			if tc.modify != nil {
				m := NewMetadata("accounts.intrinsic.ai", testClientID, newTestPublicKey(t))
				tc.modify(m)
				b, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				content = string(b)
			}
			_, err := LoadMetadata(writeTemp(t, "serviceaccount.json", content, 0644))
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("LoadMetadata() = %v, want success", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("LoadMetadata() = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestPublicKeyMatches(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := PublicKeyMatches(key.Public(), pubPEM); err != nil || !ok {
		t.Errorf("PublicKeyMatches(key, key) = %v, %v, want true, nil", ok, err)
	}
	// The comparison doesn't depend on the PEM formatting.
	if ok, err := PublicKeyMatches(key.Public(), "\n"+pubPEM+"\n"); err != nil || !ok {
		t.Errorf("PublicKeyMatches(key, reformatted key) = %v, %v, want true, nil", ok, err)
	}
	if ok, err := PublicKeyMatches(key.Public(), newTestPublicKey(t)); err != nil || ok {
		t.Errorf("PublicKeyMatches(key, other key) = %v, %v, want false, nil", ok, err)
	}
	if _, err := PublicKeyMatches(key.Public(), "not a key"); err == nil {
		t.Errorf("PublicKeyMatches(key, garbage) succeeded, want error")
	}
}
