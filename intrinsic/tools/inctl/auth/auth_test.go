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

package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/grpc/metadata"
)

// Same as authtest.NewStoreForTest which is not accessible here as long as
// this test is in the 'auth' package (cyclic dependency).
func newStoreForTest(t *testing.T) *Store {
	configDir := t.TempDir()
	return &Store{func() (string, error) { return configDir, nil }}
}

func TestRFC3339Time_Marshaling(t *testing.T) {
	tests := []struct {
		input *RFC3339Time
		// ignores want, just ensures that it can get the same value
		biDirectional bool
		want          string
	}{
		{input: toRFC3339Time(time.Now().Truncate(time.Second)), biDirectional: true},
		{input: toRFC3339Time(time.Date(2000, 1, 10, 10, 9, 8, 0, time.UTC)), biDirectional: true},
		{input: toRFC3339Time(time.Date(2023, 4, 5, 0, 8, 47, 0, time.UTC)), want: "2023-04-05T00:08:47Z"},
	}

	for _, test := range tests {
		value, err := test.input.MarshalText()
		if err != nil {
			t.Errorf("cannot marshal time: %v", err)
		}
		if test.biDirectional {
			helper := new(RFC3339Time)
			if err = helper.UnmarshalText(value); err != nil {
				t.Errorf("cannot unmarshal time (%s): %v", value, err)
			}
			input := time.Time(*test.input)
			got := time.Time(*helper)
			if !input.Equal(got) {
				t.Errorf("output mismatch: got %s; wants: %s", got, input)
			}
		} else {
			// compares with fixed want value on string basis
			if string(value) != test.want {
				t.Errorf("output mismatch: got %s; want: %s", string(value), test.want)
			}
		}
	}
}

func mustPrepareDirectoryStructure(t *testing.T, store *Store) {
	t.Helper()
	// throw away to establish directory structure
	filename, err := store.getConfigurationFilename("foo")
	if err != nil {
		t.Fatalf("giving up: cannot obtain directory structure: %v", err)
	}
	if err = os.MkdirAll(filepath.Dir(filename), directoryMode); err != nil {
		t.Fatalf("giving up: cannot create necessary directory tree: %v", err)
	}
}

func TestStore_GetConfiguration(t *testing.T) {
	store := newStoreForTest(t)

	projectName := "hello-dolly"
	config := &ProjectConfiguration{
		Name: projectName,
		Tokens: map[string]*ProjectToken{
			AliasDefaultToken: {
				APIKey:     "abcdefg.xyz",
				ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
			},
			"expired": {
				APIKey:     "abcdefg.xyz",
				ValidUntil: toRFC3339Time(time.Now().Add(-24 * time.Hour)),
			},
			"no-key": {
				APIKey:     "",
				ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
			},
			"empty-value": {},
			"nil-value":   nil,
		},
	}
	err := store.WriteConfiguration(config)
	if err != nil {
		t.Errorf("error writing configuration to persistent store: %v", err)
	}

	readConfig, err := store.GetConfiguration(projectName)
	if err != nil {
		t.Errorf("cannot load project configuration: %v", err)
	}

	diff := cmp.Diff(config, readConfig, cmpopts.IgnoreUnexported(RFC3339Time{}))

	if diff != "" {
		t.Errorf("unexpected configuration value: %s", diff)
	}

	tests := []struct {
		alias   string
		isValid bool
	}{
		{alias: AliasDefaultToken, isValid: true},
		{alias: "empty-value", isValid: false},
		{alias: "nil-value", isValid: false},
		{alias: "expired", isValid: false},
		{alias: "no-key", isValid: false},
	}

	for _, test := range tests {
		credentials, err := readConfig.GetCredentials(test.alias)
		if err != nil {
			t.Errorf("cannot get credentials for alias '%s': %v", test.alias, err)
		}
		err = credentials.Validate()
		if err != nil && test.isValid {
			t.Errorf("expecting valid credentials for alias '%s' but got error: %v", test.alias, err)
		} else if err == nil && !test.isValid {
			t.Errorf("expecting invalid credentials for alias '%s' but got valid", test.alias)
		}
	}

	// Test environment preference behavior: an unindexed project keeps using its
	// per-project config rather than guessing prod, while an indexed project
	// prefers the environment config.
	envName := "prod"
	envConfig := NewConfiguration(envName)
	if err := store.WriteEnvConfiguration(envConfig); err != nil {
		t.Fatalf("failed to write env config: %v", err)
	}

	got, err := store.GetConfiguration(projectName)
	if err != nil {
		t.Fatalf("GetConfiguration failed: %v", err)
	}
	if got.Name != projectName {
		t.Errorf("unindexed GetConfiguration(%q) got config for %q, want %q", projectName, got.Name, projectName)
	}

	if err := store.SetProjectEnv(projectName, envName); err != nil {
		t.Fatalf("SetProjectEnv failed: %v", err)
	}
	got, err = store.GetConfiguration(projectName)
	if err != nil {
		t.Fatalf("GetConfiguration failed: %v", err)
	}
	if got.Name != envName {
		t.Errorf("indexed GetConfiguration(%q) got config for %q, want %q", projectName, got.Name, envName)
	}

	// Test error when neither exists
	emptyStore := newStoreForTest(t)
	if _, err := emptyStore.GetConfiguration("missing-project"); err == nil {
		t.Errorf("expected error for missing configuration, got nil")
	}
}

func toRFC3339Time(time time.Time) *RFC3339Time {
	result := RFC3339Time(time)
	return &result
}

func TestStore_OrgInfoEquality(t *testing.T) {
	tests := []struct {
		name string
		want OrgInfo
	}{
		{
			name: "simple",
			want: OrgInfo{Organization: "org", Project: "project"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newStoreForTest(t)
			err := s.WriteOrgInfo(&tc.want)
			if err != nil {
				t.Fatalf("WriteOrgInfo returned an unexpected error: %v", err)
			}

			got, err := s.ReadOrgInfo(tc.want.Organization)
			if err != nil {
				t.Fatalf("OrgInfo returned an unexpected error: %v", err)
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("OrgInfo returned an unexpected diff (-want +got): %v", diff)
			}
		})
	}
}

func TestStore_AuthorizeContext(t *testing.T) {
	projectName := "friendly-name"

	tests := []struct {
		name                      string
		givenProjectConfiguration *ProjectConfiguration
		ctx                       context.Context
		projectName               string
		wantOutgoingMetadata      metadata.MD
		wantErr                   bool
	}{
		{
			name: "adds authorization header to the context",
			givenProjectConfiguration: &ProjectConfiguration{
				Name: projectName,
				Tokens: map[string]*ProjectToken{
					AliasDefaultToken: {
						APIKey:     "abcdefg.xyz",
						ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
					},
				},
			},
			ctx:                  context.Background(),
			projectName:          projectName,
			wantOutgoingMetadata: metadata.Pairs("authorization", "Bearer abcdefg.xyz"),
		},
		{
			name: "does not change an existing authorization header",
			givenProjectConfiguration: &ProjectConfiguration{
				Name: projectName,
				Tokens: map[string]*ProjectToken{
					AliasDefaultToken: {
						APIKey:     "abcdefg.xyz",
						ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
					},
				},
			},
			ctx: metadata.NewOutgoingContext(
				context.Background(),
				metadata.Pairs("authorization", "Bearer existing.token"),
			),
			projectName:          projectName,
			wantOutgoingMetadata: metadata.Pairs("authorization", "Bearer existing.token"),
		},
		{
			name: "fails if there is no authorization information for the project",
			givenProjectConfiguration: &ProjectConfiguration{
				Name: projectName,
				Tokens: map[string]*ProjectToken{
					AliasDefaultToken: {
						APIKey:     "abcdefg.xyz",
						ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
					},
				},
			},
			ctx:         context.Background(),
			projectName: "other-project",
			wantErr:     true,
		},
		{
			name: "fails if there is no default credential for the project",
			givenProjectConfiguration: &ProjectConfiguration{
				Name: projectName,
				Tokens: map[string]*ProjectToken{
					"not-default": {
						APIKey:     "abcdefg.xyz",
						ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
					},
				},
			},
			ctx:         context.Background(),
			projectName: projectName,
			wantErr:     true,
		},
		{
			name: "fails if the default credential for the project is invalid",
			givenProjectConfiguration: &ProjectConfiguration{
				Name: projectName,
				Tokens: map[string]*ProjectToken{
					AliasDefaultToken: {
						APIKey:     "", // empty key is invalid
						ValidUntil: toRFC3339Time(time.Now().Add(24 * time.Hour)),
					},
				},
			},
			ctx:         context.Background(),
			projectName: projectName,
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newStoreForTest(t)

			if err := store.WriteConfiguration(tc.givenProjectConfiguration); err != nil {
				t.Fatalf("WriteConfiguration(%v) returned an unexpected error: %v", tc.givenProjectConfiguration, err)
			}

			got, err := store.AuthorizeContext(tc.ctx, tc.projectName)
			if !tc.wantErr && err != nil {
				t.Errorf("AuthorizeContext(%v) returned an unexpected error: %v", tc.projectName, err)
			}
			if tc.wantErr && err == nil {
				t.Errorf("AuthorizeContext(%v) returned no error, want error", tc.projectName)
			}

			gotOutgoingMetadata, _ := metadata.FromOutgoingContext(got)
			if diff := cmp.Diff(tc.wantOutgoingMetadata, gotOutgoingMetadata); diff != "" {
				t.Errorf("AuthorizeContext(%v) has unexpected metadata (-want +got): %v", tc.projectName, diff)
			}
		})
	}
}

func TestStore_RemoveOrganization(t *testing.T) {
	type fields struct {
		projects []ProjectConfiguration
		orgs     []OrgInfo
	}
	type args struct {
		name string
	}
	type wants struct {
		projects []string
		orgs     []string
		wantErr  bool
	}
	tests := []struct {
		name   string
		fields fields
		args   args
		wants  wants
	}{
		{
			name: "single-organization",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args:  args{name: "first-org"},
			wants: wants{wantErr: false},
		},
		{
			name: "shared-project-not-removed",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
					{Organization: "second-org", Project: "first-project"},
				}, projects: []ProjectConfiguration{{Name: "first-project"}},
			},
			args: args{name: "first-org"},
			wants: wants{
				projects: []string{"first-project"},
				orgs:     []string{"second-org"},
				wantErr:  false,
			},
		},
		{
			name: "fail-remove-non-existent",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args: args{name: "second-org"},
			wants: wants{
				projects: []string{"first-project"},
				orgs:     []string{"first-org"},
				wantErr:  true,
			},
		},
		{
			name: "ignore-missing-project",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "second-project"},
				},
			},
			args: args{name: "first-org"},
			wants: wants{
				projects: []string{"second-project"},
				wantErr:  false,
			},
		},
		{
			name: "paired-aliases-removed-via-short-name",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
					{Organization: "first-org@first-project", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args:  args{name: "first-org"},
			wants: wants{wantErr: false},
		},
		{
			name: "paired-aliases-removed-via-qualified-name",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
					{Organization: "first-org@first-project", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args:  args{name: "first-org@first-project"},
			wants: wants{wantErr: false},
		},
		{
			name: "paired-aliases-preserve-shared-project",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
					{Organization: "first-org@first-project", Project: "first-project"},
					{Organization: "second-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args: args{name: "first-org"},
			wants: wants{
				projects: []string{"first-project"},
				orgs:     []string{"second-org"},
				wantErr:  false,
			},
		},
		{
			name: "multi-project-remove-qualified-preserves-other-project-and-legacy-alias",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "multi-org", Project: "project-b"},
					{Organization: "multi-org@project-a", Project: "project-a"},
					{Organization: "multi-org@project-b", Project: "project-b"},
				},
				projects: []ProjectConfiguration{
					{Name: "project-a"},
					{Name: "project-b"},
				},
			},
			args: args{name: "multi-org@project-a"},
			wants: wants{
				projects: []string{"project-b"},
				orgs:     []string{"multi-org", "multi-org@project-b"},
				wantErr:  false,
			},
		},
		{
			name: "multi-project-short-name-ambiguous-error",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "multi-org@project-a", Project: "project-a"},
					{Organization: "multi-org@project-b", Project: "project-b"},
				},
				projects: []ProjectConfiguration{
					{Name: "project-a"},
					{Name: "project-b"},
				},
			},
			args: args{name: "multi-org"},
			wants: wants{
				projects: []string{"project-a", "project-b"},
				orgs:     []string{"multi-org@project-a", "multi-org@project-b"},
				wantErr:  true,
			},
		},
		{
			name: "multi-project-short-name-with-legacy-bare-entry-ambiguous-error",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "multi-org", Project: "project-a"},
					{Organization: "multi-org@project-a", Project: "project-a"},
					{Organization: "multi-org@project-b", Project: "project-b"},
				},
				projects: []ProjectConfiguration{
					{Name: "project-a"},
					{Name: "project-b"},
				},
			},
			args: args{name: "multi-org"},
			wants: wants{
				projects: []string{"project-a", "project-b"},
				orgs:     []string{"multi-org", "multi-org@project-a", "multi-org@project-b"},
				wantErr:  true,
			},
		},
		{
			name: "qualified-only-removed-via-short-name",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org@first-project", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args:  args{name: "first-org"},
			wants: wants{wantErr: false},
		},
		{
			name: "short-only-removed-via-qualified-name",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args:  args{name: "first-org@first-project"},
			wants: wants{wantErr: false},
		},
		{
			name: "short-only-mismatched-qualified-name-fails",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			args: args{name: "first-org@other-project"},
			wants: wants{
				projects: []string{"first-project"},
				orgs:     []string{"first-org"},
				wantErr:  true,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStoreForTest(t)

			for _, project := range tt.fields.projects {
				err := s.WriteConfiguration(&project)
				if err != nil {
					t.Errorf("cannot write project %v: %s", project, err)
				}
			}

			for _, org := range tt.fields.orgs {
				if err := s.WriteOrgInfo(&org); err != nil {
					t.Errorf("cannot write organization %v: %s", org, err)
				}
			}

			if err := s.RemoveOrganization(tt.args.name); (err != nil) != tt.wants.wantErr {
				t.Errorf("RemoveOrganization() error = %v, wantErr %v", err, tt.wants.wantErr)
			}

			projects, err := s.ListConfigurations()
			if err != nil {
				t.Errorf("unexpected error listing projects: %s", err)
			}
			slices.Sort(projects)
			slices.Sort(tt.wants.projects)
			orgs, err := s.ListOrgs()
			if err != nil {
				t.Errorf("unexpected error listing orgs: %s", err)
			}
			slices.Sort(orgs)
			slices.Sort(tt.wants.orgs)
			if diff := cmp.Diff(projects, tt.wants.projects); diff != "" {
				t.Errorf("unexpected projects: %q", diff)
			}
			if diff := cmp.Diff(orgs, tt.wants.orgs); diff != "" {
				t.Errorf("unexpected organizations: %q", diff)
			}
		})
	}
}

func TestStore_RemoveAllKnownCredentials(t *testing.T) {
	type fields struct {
		projects []ProjectConfiguration
		orgs     []OrgInfo
	}
	type args struct {
		name string
	}
	tests := []struct {
		name    string
		fields  fields
		wantErr bool
	}{
		{
			name: "single-organization",
			fields: fields{
				orgs: []OrgInfo{
					{Organization: "first-org", Project: "first-project"},
				},
				projects: []ProjectConfiguration{
					{Name: "first-project"},
				},
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStoreForTest(t)

			for _, project := range tt.fields.projects {
				err := s.WriteConfiguration(&project)
				if err != nil {
					t.Errorf("cannot write project %v: %s", project, err)
				}
			}

			for _, org := range tt.fields.orgs {
				if err := s.WriteOrgInfo(&org); err != nil {
					t.Errorf("cannot write organization %v: %s", org, err)
				}
			}

			if err := s.RemoveAllKnownCredentials(); (err != nil) != tt.wantErr {
				t.Errorf("RemoveOrganization() error = %v, wantErr %v", err, tt.wantErr)
			}

			projects, err := s.ListConfigurations()
			if err != nil {
				t.Errorf("unexpected error listing projects: %s", err)
			}
			if len(projects) != 0 {
				t.Errorf("unexpected projects found: %q", strings.Join(projects, ", "))
			}

			orgs, err := s.ListOrgs()
			if err != nil {
				t.Errorf("unexpected error listing orgs: %s", err)
			}
			if len(orgs) != 0 {
				t.Errorf("unexpected organizations found: %q", strings.Join(orgs, ", "))
			}
		})
	}
}

func TestStore_UpsertEnvConfig(t *testing.T) {
	store := newStoreForTest(t)
	envName := "test-env"
	alias := "default"
	apiKey := "test-api-key"

	// 1. Upsert should create a new configuration if it doesn't exist
	if err := store.UpsertEnvConfig(envName, alias, apiKey); err != nil {
		t.Fatalf("UpsertEnvConfig returned unexpected error: %v", err)
	}

	config, err := store.GetEnvConfiguration(envName)
	if err != nil {
		t.Fatalf("GetEnvConfiguration returned unexpected error: %v", err)
	}

	creds, err := config.GetCredentials(alias)
	if err != nil {
		t.Fatalf("GetCredentials returned unexpected error: %v", err)
	}

	if creds.APIKey != apiKey {
		t.Errorf("got APIKey %q, want %q", creds.APIKey, apiKey)
	}

	// 2. Upsert should update existing configuration
	newAPIKey := "new-test-api-key"
	if err := store.UpsertEnvConfig(envName, alias, newAPIKey); err != nil {
		t.Fatalf("UpsertEnvConfig returned unexpected error: %v", err)
	}

	config, err = store.GetEnvConfiguration(envName)
	if err != nil {
		t.Fatalf("GetEnvConfiguration returned unexpected error: %v", err)
	}

	creds, err = config.GetCredentials(alias)
	if err != nil {
		t.Fatalf("GetCredentials returned unexpected error: %v", err)
	}

	if creds.APIKey != newAPIKey {
		t.Errorf("got APIKey %q, want %q", creds.APIKey, newAPIKey)
	}
}

func TestStore_UpsertProjectConfig(t *testing.T) {
	store := newStoreForTest(t)
	projectName := "test-project"
	alias := "default"
	apiKey := "test-api-key"

	// 1. Upsert should create a new configuration if it doesn't exist
	if err := store.UpsertProjectConfig(projectName, alias, apiKey); err != nil {
		t.Fatalf("UpsertProjectConfig returned unexpected error: %v", err)
	}

	config, err := store.GetProjectConfiguration(projectName)
	if err != nil {
		t.Fatalf("GetProjectConfiguration returned unexpected error: %v", err)
	}

	creds, err := config.GetCredentials(alias)
	if err != nil {
		t.Fatalf("GetCredentials returned unexpected error: %v", err)
	}

	if creds.APIKey != apiKey {
		t.Errorf("got APIKey %q, want %q", creds.APIKey, apiKey)
	}

	// 2. Upsert should update existing configuration
	newAPIKey := "new-test-api-key"
	if err := store.UpsertProjectConfig(projectName, alias, newAPIKey); err != nil {
		t.Fatalf("UpsertProjectConfig returned unexpected error: %v", err)
	}

	config, err = store.GetProjectConfiguration(projectName)
	if err != nil {
		t.Fatalf("GetProjectConfiguration returned unexpected error: %v", err)
	}

	creds, err = config.GetCredentials(alias)
	if err != nil {
		t.Fatalf("GetCredentials returned unexpected error: %v", err)
	}

	if creds.APIKey != newAPIKey {
		t.Errorf("got APIKey %q, want %q", creds.APIKey, newAPIKey)
	}
}

func TestNewCloudConnection_MissingProjectAndOrgReturnsErrCredentialsRequired(t *testing.T) {
	ctx := context.Background()
	if _, err := NewCloudConnection(ctx); !errors.Is(err, ErrCredentialsRequired) {
		t.Errorf("NewCloudConnection(ctx) error = %v, want %v", err, ErrCredentialsRequired)
	}
	if _, err := NewCloudClient(ctx); !errors.Is(err, ErrCredentialsRequired) {
		t.Errorf("NewCloudClient(ctx) error = %v, want %v", err, ErrCredentialsRequired)
	}
}

func TestWriteJSONFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	path := filepath.Join(dir, "config.json")

	if err := writeJSONFile(path, map[string]string{"k": "v1"}); err != nil {
		t.Fatalf("writeJSONFile(initial) failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(%s) failed: %v", path, err)
	}
	if got := info.Mode().Perm(); got != fileMode {
		t.Errorf("file mode = %o, want %o", got, fileMode)
	}

	// Overwriting replaces content atomically and leaves no temp files behind.
	if err := writeJSONFile(path, map[string]string{"k": "v2"}); err != nil {
		t.Fatalf("writeJSONFile(overwrite) failed: %v", err)
	}

	// A serialization error must not corrupt the existing file or leak temp files.
	if err := writeJSONFile(path, make(chan int)); err == nil {
		t.Fatal("writeJSONFile(unserializable) expected error, got nil")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%s) failed: %v", path, err)
	}
	if got, want := string(data), "{\n  \"k\": \"v2\"\n}\n"; got != want {
		t.Errorf("file content = %q, want %q", got, want)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("os.ReadDir(%s) failed: %v", dir, err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Errorf("unexpected directory entries: %v", entries)
	}
}

func TestStore_ProjectEnvIndexAndOrgInfoEnvironment(t *testing.T) {
	store := newStoreForTest(t)

	// Unknown project defaults to prod.
	if got, ok := store.LookupProjectEnv("unknown-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(unknown-proj) = (%q, %v), want (\"\", false)", got, ok)
	}
	if got := store.ResolveProjectEnv("unknown-proj"); got != EnvProd {
		t.Errorf("ResolveProjectEnv(unknown-proj) = %q, want %q", got, EnvProd)
	}

	// WriteOrgInfo with Environment persists both OrgInfo and the project->env index.
	wantOrg := OrgInfo{Organization: "myorg@dev-proj", Project: "dev-proj", Environment: EnvDev}
	if err := store.WriteOrgInfo(&wantOrg); err != nil {
		t.Fatalf("WriteOrgInfo() failed: %v", err)
	}
	gotOrg, err := store.ReadOrgInfo("myorg@dev-proj")
	if err != nil {
		t.Fatalf("ReadOrgInfo() failed: %v", err)
	}
	if diff := cmp.Diff(wantOrg, gotOrg); diff != "" {
		t.Errorf("ReadOrgInfo() diff (-want +got):\n%s", diff)
	}
	if got, ok := store.LookupProjectEnv("dev-proj"); !ok || got != EnvDev {
		t.Errorf("LookupProjectEnv(dev-proj) = (%q, %v), want (%q, true)", got, ok, EnvDev)
	}

	// GetConfiguration uses the indexed environment token.
	if err := store.UpsertEnvConfig(EnvDev, AliasDefaultToken, "dev-key"); err != nil {
		t.Fatalf("UpsertEnvConfig(dev) failed: %v", err)
	}
	if err := store.UpsertEnvConfig(EnvProd, AliasDefaultToken, "prod-key"); err != nil {
		t.Fatalf("UpsertEnvConfig(prod) failed: %v", err)
	}
	cfg, err := store.GetConfiguration("dev-proj")
	if err != nil {
		t.Fatalf("GetConfiguration(dev-proj) failed: %v", err)
	}
	cred, err := cfg.GetDefaultCredentials()
	if err != nil {
		t.Fatalf("GetDefaultCredentials() failed: %v", err)
	}
	if cred.APIKey != "dev-key" {
		t.Errorf("GetConfiguration(dev-proj) APIKey = %q, want %q", cred.APIKey, "dev-key")
	}

	// An unindexed project with an existing per-project config must not silently
	// load prod.user-token instead of its own per-project credentials.
	if err := store.UpsertProjectConfig("legacy-nonprod-proj", AliasDefaultToken, "legacy-nonprod-key"); err != nil {
		t.Fatalf("UpsertProjectConfig(legacy-nonprod-proj) failed: %v", err)
	}
	cfg, err = store.GetConfiguration("legacy-nonprod-proj")
	if err != nil {
		t.Fatalf("GetConfiguration(legacy-nonprod-proj) failed: %v", err)
	}
	cred, err = cfg.GetDefaultCredentials()
	if err != nil {
		t.Fatalf("GetDefaultCredentials() failed: %v", err)
	}
	if cred.APIKey != "legacy-nonprod-key" {
		t.Errorf("GetConfiguration(legacy-nonprod-proj) APIKey = %q, want %q", cred.APIKey, "legacy-nonprod-key")
	}

	// An unindexed project with no per-project config falls back to prod.user-token.
	cfg, err = store.GetConfiguration("unindexed-prod-proj")
	if err != nil {
		t.Fatalf("GetConfiguration(unindexed-prod-proj) failed: %v", err)
	}
	cred, err = cfg.GetDefaultCredentials()
	if err != nil {
		t.Fatalf("GetDefaultCredentials() failed: %v", err)
	}
	if cred.APIKey != "prod-key" {
		t.Errorf("GetConfiguration(unindexed-prod-proj) APIKey = %q, want %q", cred.APIKey, "prod-key")
	}

	// RemoveAllKnownCredentials removes the index file as well.
	if err := store.RemoveAllKnownCredentials(); err != nil {
		t.Fatalf("RemoveAllKnownCredentials() failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("dev-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(dev-proj) after RemoveAllKnownCredentials = (%q, %v), want (\"\", false)", got, ok)
	}
}

func TestEnvDomainHelpers(t *testing.T) {
	for _, tc := range []struct {
		env          string
		valid        bool
		wantPortal   string
		wantAccounts string
		wantAssets   string
	}{
		{EnvProd, true, "flowstate.intrinsic.ai", "accounts.intrinsic.ai", "assets.intrinsic.ai"},
		{EnvStaging, true, "flowstate-qa.intrinsic.ai", "accounts-qa.intrinsic.ai", "assets-qa.intrinsic.ai"},
		{EnvDev, true, "flowstate-dev.intrinsic.ai", "accounts-dev.intrinsic.ai", "assets-dev.intrinsic.ai"},
		{"invalid", false, "", "", ""},
	} {
		if got := IsValidEnv(tc.env); got != tc.valid {
			t.Errorf("IsValidEnv(%q) = %v, want %v", tc.env, got, tc.valid)
		}
		if got := PortalDomain(tc.env); got != tc.wantPortal {
			t.Errorf("PortalDomain(%q) = %q, want %q", tc.env, got, tc.wantPortal)
		}
		if got := AccountsDomain(tc.env); got != tc.wantAccounts {
			t.Errorf("AccountsDomain(%q) = %q, want %q", tc.env, got, tc.wantAccounts)
		}
		if got := AssetsDomain(tc.env); got != tc.wantAssets {
			t.Errorf("AssetsDomain(%q) = %q, want %q", tc.env, got, tc.wantAssets)
		}
	}
	if got, want := ComputeDomain("my-proj"), "www.endpoints.my-proj.cloud.goog"; got != want {
		t.Errorf("ComputeDomain(my-proj) = %q, want %q", got, want)
	}
	if got := ComputeDomain(""); got != "" {
		t.Errorf("ComputeDomain(\"\") = %q, want \"\"", got)
	}
}

func TestStore_LookupProjectEnvFallbackResolver(t *testing.T) {
	store := newStoreForTest(t)
	t.Cleanup(func() {
		RegisterProjectEnvResolver(nil)
	})

	var calls int
	RegisterProjectEnvResolver(func(_ context.Context, project string) (string, error) {
		calls++
		switch project {
		case "staging-proj":
			return EnvStaging, nil
		case "invalid-env-proj":
			return "bogus", nil
		default:
			return "", errors.New("not found")
		}
	})

	// Cache miss queries the fallback resolver and backfills projects.json.
	if got, ok := store.LookupProjectEnv("staging-proj"); !ok || got != EnvStaging {
		t.Fatalf("LookupProjectEnv(staging-proj) = (%q, %v), want (%q, true)", got, ok, EnvStaging)
	}
	if calls != 1 {
		t.Fatalf("resolver called %d times, want 1", calls)
	}

	// Second lookup hits the local index without calling the resolver again.
	if got, ok := store.LookupProjectEnv("staging-proj"); !ok || got != EnvStaging {
		t.Fatalf("cached LookupProjectEnv(staging-proj) = (%q, %v), want (%q, true)", got, ok, EnvStaging)
	}
	if calls != 1 {
		t.Fatalf("resolver called %d times after backfill, want 1", calls)
	}

	// Clearing the resolver still serves the backfilled local index entry.
	RegisterProjectEnvResolver(nil)
	if got, ok := store.LookupProjectEnv("staging-proj"); !ok || got != EnvStaging {
		t.Fatalf("persisted LookupProjectEnv(staging-proj) = (%q, %v), want (%q, true)", got, ok, EnvStaging)
	}

	// Invalid env or resolver error returns ("", false) without persisting.
	RegisterProjectEnvResolver(func(_ context.Context, project string) (string, error) {
		if project == "invalid-env-proj" {
			return "bogus", nil
		}
		return "", errors.New("lookup failed")
	})
	if got, ok := store.LookupProjectEnv("invalid-env-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(invalid-env-proj) = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := store.LookupProjectEnv("unknown-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(unknown-proj) = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := (*Store)(nil).LookupProjectEnv("staging-proj"); ok || got != "" {
		t.Errorf("(*Store)(nil).LookupProjectEnv(staging-proj) = (%q, %v), want (\"\", false)", got, ok)
	}
}

func TestStore_ResolveEnv(t *testing.T) {
	store := newStoreForTest(t)
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "staging-org@staging-proj",
		Project:      "staging-proj",
		Environment:  EnvStaging,
	}); err != nil {
		t.Fatalf("WriteOrgInfo() failed: %v", err)
	}
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "legacy-org",
		Project:      "staging-proj",
	}); err != nil {
		t.Fatalf("WriteOrgInfo(legacy) failed: %v", err)
	}
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "corrupt-org",
		Project:      "corrupt-proj",
		Environment:  "bogus",
	}); err != nil {
		t.Fatalf("WriteOrgInfo(corrupt) failed: %v", err)
	}
	if err := store.SetProjectEnv("dev-proj", EnvDev); err != nil {
		t.Fatalf("SetProjectEnv() failed: %v", err)
	}

	tests := []struct {
		name    string
		store   *Store
		env     string
		org     string
		project string
		want    string
	}{
		{
			name:  "default_prod",
			store: store,
			want:  EnvProd,
		},
		{
			name:  "nil_store_defaults_to_prod",
			store: nil,
			org:   "staging-org@staging-proj",
			want:  EnvProd,
		},
		{
			name:  "explicit_env_returned_verbatim",
			store: store,
			env:   "invalid-env",
			org:   "staging-org@staging-proj",
			want:  "invalid-env",
		},
		{
			name:    "qualified_org_overrides_project_index",
			store:   store,
			org:     "staging-org@staging-proj",
			project: "dev-proj",
			want:    EnvStaging,
		},
		{
			name:    "unqualified_org_matches_qualified_org_info",
			store:   store,
			org:     "staging-org",
			project: "staging-proj",
			want:    EnvStaging,
		},
		{
			name:    "project_index",
			store:   store,
			project: "dev-proj",
			want:    EnvDev,
		},
		{
			name:  "legacy_org_info_resolves_via_stored_project",
			store: store,
			org:   "legacy-org",
			want:  EnvStaging,
		},
		{
			name:  "unstored_qualified_org_resolves_via_project_suffix",
			store: store,
			org:   "other-org@dev-proj",
			want:  EnvDev,
		},
		{
			name:    "explicit_project_overrides_legacy_org_project",
			store:   store,
			org:     "legacy-org",
			project: "dev-proj",
			want:    EnvDev,
		},
		{
			name:    "ignores_invalid_stored_env_and_defaults_to_prod",
			store:   store,
			org:     "corrupt-org",
			project: "corrupt-proj",
			want:    EnvProd,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.store.ResolveEnv(tc.env, tc.org, tc.project); got != tc.want {
				t.Errorf("ResolveEnv(%q, %q, %q) = %q, want %q", tc.env, tc.org, tc.project, got, tc.want)
			}
		})
	}
}

func TestStore_ResolveEnv_BareOrgDoesNotOverrideDifferentProject(t *testing.T) {
	store := newStoreForTest(t)

	// Bare org file written by a prod login.
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "myorg",
		Project:      "prod-proj",
		Environment:  EnvProd,
	}); err != nil {
		t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
	}
	// Pre-migration qualified org file for a dev project (no Environment field yet).
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "myorg@dev-proj",
		Project:      "dev-proj",
	}); err != nil {
		t.Fatalf("WriteOrgInfo(qualified) failed: %v", err)
	}
	// Legacy qualified org file with neither Environment nor Project populated.
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "empty-org@dev-proj",
	}); err != nil {
		t.Fatalf("WriteOrgInfo(empty-qualified) failed: %v", err)
	}
	// Bare org file whose stored project matches the requested project.
	if err := store.WriteOrgInfo(&OrgInfo{
		Organization: "bare-staging-org",
		Project:      "bare-staging-proj",
		Environment:  EnvStaging,
	}); err != nil {
		t.Fatalf("WriteOrgInfo(bare-staging) failed: %v", err)
	}
	if err := store.SetProjectEnv("dev-proj", EnvDev); err != nil {
		t.Fatalf("SetProjectEnv(dev-proj) failed: %v", err)
	}
	if err := store.SetProjectEnv("other-dev-proj", EnvDev); err != nil {
		t.Fatalf("SetProjectEnv(other-dev-proj) failed: %v", err)
	}

	tests := []struct {
		name    string
		org     string
		project string
		want    string
	}{
		{
			name:    "legacy_qualified_org_does_not_fall_through_to_bare_org",
			org:     "myorg",
			project: "dev-proj",
			want:    EnvDev,
		},
		{
			name:    "missing_qualified_org_ignores_bare_org_for_different_project",
			org:     "myorg",
			project: "other-dev-proj",
			want:    EnvDev,
		},
		{
			name:    "bare_org_used_when_project_matches",
			org:     "bare-staging-org",
			project: "bare-staging-proj",
			want:    EnvStaging,
		},
		{
			name: "legacy_qualified_org_without_project_uses_suffix",
			org:  "empty-org@dev-proj",
			want: EnvDev,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := store.ResolveEnv("", tc.org, tc.project); got != tc.want {
				t.Errorf("ResolveEnv(\"\", %q, %q) = %q, want %q", tc.org, tc.project, got, tc.want)
			}
		})
	}
}

func TestStore_ProjectEnvMutationsAndCleanup(t *testing.T) {
	store := newStoreForTest(t)

	// Validation errors.
	if err := store.SetProjectEnv("", EnvProd); err == nil {
		t.Error("SetProjectEnv(\"\", prod) expected error, got nil")
	}
	if err := store.SetProjectEnv("my-proj", ""); err == nil {
		t.Error("SetProjectEnv(my-proj, \"\") expected error, got nil")
	}
	if err := store.SetProjectEnv("my-proj", "qa"); err == nil {
		t.Error("SetProjectEnv(my-proj, qa) expected error, got nil")
	}

	// JSON null and corrupt JSON in projects.json are handled safely without panic.
	indexPath, err := store.getProjectEnvIndexFilename()
	if err != nil {
		t.Fatalf("getProjectEnvIndexFilename() failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(indexPath), directoryMode); err != nil {
		t.Fatalf("MkdirAll() failed: %v", err)
	}
	for _, raw := range []string{"null\n", "{not-json"} {
		if err := os.WriteFile(indexPath, []byte(raw), fileMode); err != nil {
			t.Fatalf("WriteFile(%q) failed: %v", raw, err)
		}
		if err := store.SetProjectEnv("my-proj", EnvStaging); err != nil {
			t.Fatalf("SetProjectEnv after %q failed: %v", raw, err)
		}
		if got, ok := store.LookupProjectEnv("my-proj"); !ok || got != EnvStaging {
			t.Errorf("LookupProjectEnv(my-proj) = (%q, %v), want (%q, true)", got, ok, EnvStaging)
		}
	}

	// Updating existing env and RemoveProjectEnv (existing, missing, empty).
	if err := store.SetProjectEnv("my-proj", EnvDev); err != nil {
		t.Fatalf("SetProjectEnv(update) failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("my-proj"); !ok || got != EnvDev {
		t.Errorf("LookupProjectEnv(my-proj) = (%q, %v), want (%q, true)", got, ok, EnvDev)
	}
	if err := store.RemoveProjectEnv(""); err != nil {
		t.Errorf("RemoveProjectEnv(\"\") failed: %v", err)
	}
	if err := store.RemoveProjectEnv("missing-proj"); err != nil {
		t.Errorf("RemoveProjectEnv(missing-proj) failed: %v", err)
	}
	if err := store.RemoveProjectEnv("my-proj"); err != nil {
		t.Fatalf("RemoveProjectEnv(my-proj) failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("my-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(my-proj) after remove = (%q, %v), want (\"\", false)", got, ok)
	}

	// RemoveConfiguration cleans up the project's index entry.
	if err := store.UpsertProjectConfig("cfg-proj", AliasDefaultToken, "k"); err != nil {
		t.Fatalf("UpsertProjectConfig() failed: %v", err)
	}
	if err := store.SetProjectEnv("cfg-proj", EnvStaging); err != nil {
		t.Fatalf("SetProjectEnv() failed: %v", err)
	}
	if err := store.RemoveConfiguration("cfg-proj"); err != nil {
		t.Fatalf("RemoveConfiguration() failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("cfg-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(cfg-proj) after RemoveConfiguration = (%q, %v), want (\"\", false)", got, ok)
	}

	// RemoveOrganization preserves shared project's index entry until the last org is removed.
	for _, org := range []string{"org-a", "org-b"} {
		if err := store.WriteOrgInfo(&OrgInfo{Organization: org, Project: "shared-proj", Environment: EnvDev}); err != nil {
			t.Fatalf("WriteOrgInfo(%s) failed: %v", org, err)
		}
	}
	if err := store.RemoveOrganization("org-a"); err != nil {
		t.Fatalf("RemoveOrganization(org-a) failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("shared-proj"); !ok || got != EnvDev {
		t.Errorf("LookupProjectEnv(shared-proj) with org-b remaining = (%q, %v), want (%q, true)", got, ok, EnvDev)
	}
	if err := store.RemoveOrganization("org-b"); err != nil {
		t.Fatalf("RemoveOrganization(org-b) failed: %v", err)
	}
	if got, ok := store.LookupProjectEnv("shared-proj"); ok || got != "" {
		t.Errorf("LookupProjectEnv(shared-proj) after removing last org = (%q, %v), want (\"\", false)", got, ok)
	}

	// Concurrent SetProjectEnv calls must not lose updates.
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := store.SetProjectEnv(fmt.Sprintf("conc-proj-%d", i), EnvStaging); err != nil {
				t.Errorf("concurrent SetProjectEnv(%d) failed: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	for i := range 10 {
		p := fmt.Sprintf("conc-proj-%d", i)
		if got, ok := store.LookupProjectEnv(p); !ok || got != EnvStaging {
			t.Errorf("LookupProjectEnv(%s) after concurrent writes = (%q, %v), want (%q, true)", p, got, ok, EnvStaging)
		}
	}
}

func TestReadOrgInfoForProject(t *testing.T) {
	tests := []struct {
		name         string
		setup        func(t *testing.T, store *Store)
		org          string
		project      string
		wantInfo     OrgInfo
		wantErr      bool
		wantNotExist bool
	}{
		{
			name: "prefers qualified org@project over bare org for different project",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg",
					Project:      "dev-proj",
					Environment:  EnvDev,
				}); err != nil {
					t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
				}
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg@staging-proj",
					Project:      "staging-proj",
					Environment:  EnvStaging,
				}); err != nil {
					t.Fatalf("WriteOrgInfo(qualified) failed: %v", err)
				}
			},
			org:     "myorg",
			project: "staging-proj",
			wantInfo: OrgInfo{
				Organization: "myorg@staging-proj",
				Project:      "staging-proj",
				Environment:  EnvStaging,
			},
		},
		{
			name: "reads qualified org@project when bare org does not exist",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg@myproj",
					Project:      "myproj",
					Environment:  EnvProd,
				}); err != nil {
					t.Fatalf("WriteOrgInfo(qualified) failed: %v", err)
				}
			},
			org:     "myorg",
			project: "myproj",
			wantInfo: OrgInfo{
				Organization: "myorg@myproj",
				Project:      "myproj",
				Environment:  EnvProd,
			},
		},
		{
			name: "falls back to bare org when qualified is absent and project matches",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "legacyorg",
					Project:      "legacyproj",
				}); err != nil {
					t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
				}
			},
			org:     "legacyorg",
			project: "legacyproj",
			wantInfo: OrgInfo{
				Organization: "legacyorg",
				Project:      "legacyproj",
			},
		},
		{
			name: "rejects bare org fallback when bare org belongs to another project",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg",
					Project:      "dev-proj",
					Environment:  EnvDev,
				}); err != nil {
					t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
				}
			},
			org:          "myorg",
			project:      "other-proj",
			wantErr:      true,
			wantNotExist: true,
		},
		{
			name: "propagates corrupt qualified org file error without falling back",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg",
					Project:      "myproj",
				}); err != nil {
					t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
				}
				corruptPath, err := store.orgFilename("myorg@myproj")
				if err != nil {
					t.Fatalf("orgFilename() failed: %v", err)
				}
				if err := os.WriteFile(corruptPath, []byte("{corrupt"), 0o600); err != nil {
					t.Fatalf("WriteFile(%q) failed: %v", corruptPath, err)
				}
			},
			org:     "myorg",
			project: "myproj",
			wantErr: true,
		},
		{
			name: "reads bare org directly when project is empty",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg",
					Project:      "myproj",
				}); err != nil {
					t.Fatalf("WriteOrgInfo(bare) failed: %v", err)
				}
			},
			org:     "myorg",
			project: "",
			wantInfo: OrgInfo{
				Organization: "myorg",
				Project:      "myproj",
			},
		},
		{
			name: "reads already-qualified org directly",
			setup: func(t *testing.T, store *Store) {
				if err := store.WriteOrgInfo(&OrgInfo{
					Organization: "myorg@myproj",
					Project:      "myproj",
					Environment:  EnvStaging,
				}); err != nil {
					t.Fatalf("WriteOrgInfo(qualified) failed: %v", err)
				}
			},
			org:     "myorg@myproj",
			project: "myproj",
			wantInfo: OrgInfo{
				Organization: "myorg@myproj",
				Project:      "myproj",
				Environment:  EnvStaging,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newStoreForTest(t)
			if tc.setup != nil {
				tc.setup(t, store)
			}

			gotInfo, err := store.ReadOrgInfoForProject(tc.org, tc.project)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ReadOrgInfoForProject(%q, %q) succeeded (%+v), want error", tc.org, tc.project, gotInfo)
				}
				if gotNotExist := errors.Is(err, os.ErrNotExist); gotNotExist != tc.wantNotExist {
					t.Errorf("errors.Is(err, os.ErrNotExist) = %v (err=%v), want %v", gotNotExist, err, tc.wantNotExist)
				}
				return
			}
			if err != nil {
				t.Fatalf("ReadOrgInfoForProject(%q, %q) unexpected error: %v", tc.org, tc.project, err)
			}
			if diff := cmp.Diff(tc.wantInfo, gotInfo); diff != "" {
				t.Errorf("OrgInfo diff (-want +got):\n%s", diff)
			}
		})
	}
}
