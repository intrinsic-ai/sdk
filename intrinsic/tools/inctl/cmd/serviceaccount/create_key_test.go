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

package serviceaccount

import (
	"context"
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"intrinsic/tools/inctl/cmd/serviceaccount/credential"
	"intrinsic/tools/inctl/util/accounts/accounts"
	"intrinsic/tools/inctl/util/orgutil"

	"github.com/spf13/viper"
)

// setUpCreateKey sets the flags of create-key to write to a temporary
// directory.
func setUpCreateKey(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	flagCredential = filepath.Join(dir, "credential.json")
	flagMetadata = filepath.Join(dir, "serviceaccount.json")
}

func TestCreateKeyRejectsOrgFlag(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	cmd.Flags().String(orgutil.KeyOrganization, "", "")
	if err := cmd.Flags().Set(orgutil.KeyOrganization, testOrg); err != nil {
		t.Fatal(err)
	}

	if err := createKeyCmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "register --org") {
		t.Errorf("create-key --org = %v, want error pointing to register --org", err)
	}
	assertNotExist(t, flagCredential, flagMetadata)
}

func TestCreateKey(t *testing.T) {
	cmd, out, _ := setUp(t, &fakeClient{})
	// create-key must work offline.
	accounts.NewResourceManagerV1Client = func(context.Context, *viper.Viper) (accounts.ResourceManagerV1Client, error) {
		t.Fatal("create-key created a client, want it to work offline")
		return nil, nil
	}
	// The environment comes only from --env, not from the login of an
	// organization.
	vipr.Set(orgutil.KeyEnvironment, "dev")
	accounts.AccountsDomain = func(v *viper.Viper) (string, error) {
		if got := v.GetString(orgutil.KeyOrganization); got != "" {
			t.Errorf("create-key resolved the environment with org %q, want only --env", got)
		}
		if got := v.GetString(orgutil.KeyEnvironment); got != "dev" {
			t.Errorf("create-key resolved the environment with env %q, want dev", got)
		}
		return "accounts-dev.intrinsic.ai", nil
	}
	setUpCreateKey(t)

	if err := createKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create-key failed: %v", err)
	}

	c, err := credential.Load(flagCredential)
	if err != nil {
		t.Fatalf("credential.Load() failed: %v", err)
	}
	if err := credential.ValidateID(c.ClientID); err != nil {
		t.Errorf("credential file has invalid client_id: %v", err)
	}
	if c.Audience != "https://accounts-dev.intrinsic.ai" {
		t.Errorf("credential file = %v, want audience https://accounts-dev.intrinsic.ai", c)
	}
	m, err := credential.LoadMetadata(flagMetadata)
	if err != nil {
		t.Fatalf("credential.LoadMetadata() failed: %v", err)
	}
	if m.ClientID != c.ClientID || m.Audience != c.Audience {
		t.Errorf("metadata = %+v, want client_id %s, audience %s", m, c.ClientID, c.Audience)
	}
	// The public key in the metadata must match the private key in the
	// credential file.
	signer, err := credential.ParsePrivateKey(c.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := credential.PublicKeyMatches(signer.Public(), m.PublicKey); err != nil || !ok {
		t.Errorf("metadata public key doesn't match the credential's private key: %v, %v", ok, err)
	}
	if _, ok := signer.Public().(*ecdsa.PublicKey); !ok {
		t.Errorf("generated key is %T, want ECDSA", signer.Public())
	}

	for _, want := range []string{
		c.ClientID,
		"inctl service-account register --metadata=" + flagMetadata,
		"Treat it like a password",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("create-key output = %q, want it to contain %q", out.String(), want)
		}
	}
}

func TestCreateKeyGeneratesNewIDs(t *testing.T) {
	ids := map[string]bool{}
	for i := 0; i < 2; i++ {
		cmd, _, _ := setUp(t, &fakeClient{})
		setUpCreateKey(t)
		if err := createKeyCmd.RunE(cmd, nil); err != nil {
			t.Fatalf("create-key failed: %v", err)
		}
		m, err := credential.LoadMetadata(flagMetadata)
		if err != nil {
			t.Fatal(err)
		}
		ids[m.ClientID] = true
	}
	if len(ids) != 2 {
		t.Errorf("create-key generated the same ID twice: %v", ids)
	}
}

func TestCreateKeyWithID(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	flagID = testSAID

	if err := createKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create-key failed: %v", err)
	}

	f, err := credential.Load(flagCredential)
	if err != nil {
		t.Fatal(err)
	}
	m, err := credential.LoadMetadata(flagMetadata)
	if err != nil {
		t.Fatal(err)
	}
	if f.ClientID != testSAID || m.ClientID != testSAID {
		t.Errorf("client IDs = %s, %s, want %s", f.ClientID, m.ClientID, testSAID)
	}
}

func TestCreateKeyRejectsInvalidID(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	flagID = testEmail

	if err := createKeyCmd.RunE(cmd, nil); err == nil {
		t.Errorf("create-key --id=%s succeeded, want error", flagID)
	}
	assertNotExist(t, flagCredential, flagMetadata)
}

func TestCreateKeyWithPublicKey(t *testing.T) {
	cmd, out, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	key, err := credential.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubPEM, err := credential.EncodePublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	flagPublicKey = filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(flagPublicKey, []byte(pubPEM), 0644); err != nil {
		t.Fatal(err)
	}

	if err := createKeyCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("create-key failed: %v", err)
	}

	m, err := credential.LoadMetadata(flagMetadata)
	if err != nil {
		t.Fatal(err)
	}
	if m.PublicKey != pubPEM {
		t.Errorf("metadata public key = %q, want %q", m.PublicKey, pubPEM)
	}
	f, err := credential.Load(flagCredential)
	if err != nil {
		t.Fatalf("credential.Load() failed: %v", err)
	}
	if f.PrivateKey != "" {
		t.Errorf("credential file has a private key, want none")
	}
	if f.ClientID != m.ClientID {
		t.Errorf("credential client_id = %s, want %s", f.ClientID, m.ClientID)
	}
	if strings.Contains(out.String(), "Treat it like a password") {
		t.Errorf("create-key output = %q, want no private key warning", out.String())
	}
}

func TestCreateKeyRefusesExistingCredential(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	if err := os.WriteFile(flagCredential, []byte("precious"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := createKeyCmd.RunE(cmd, nil); err == nil {
		t.Errorf("create-key succeeded with an existing credential file, want error")
	}
	assertContent(t, flagCredential, "precious")
	assertNotExist(t, flagMetadata)
}

func TestCreateKeyRefusesExistingMetadata(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	if err := os.WriteFile(flagMetadata, []byte("precious"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := createKeyCmd.RunE(cmd, nil); err == nil {
		t.Errorf("create-key succeeded with an existing metadata file, want error")
	}
	assertContent(t, flagMetadata, "precious")
	// The credential file must not be left behind without its metadata.
	assertNotExist(t, flagCredential)
}

func TestCreateKeyRejectsSamePath(t *testing.T) {
	cmd, _, _ := setUp(t, &fakeClient{})
	setUpCreateKey(t)
	flagMetadata = flagCredential

	if err := createKeyCmd.RunE(cmd, nil); err == nil {
		t.Errorf("create-key with the same path for both files succeeded, want error")
	}
	assertNotExist(t, flagCredential)
}

func assertNotExist(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s exists, want it not to: %v", path, err)
		}
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("%s = %q, want %q", path, b, want)
	}
}
