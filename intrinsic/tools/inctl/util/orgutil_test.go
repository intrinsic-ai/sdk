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

package orgutil

import (
	"strings"
	"testing"

	"intrinsic/tools/inctl/auth/auth"
	"intrinsic/tools/inctl/auth/authtest"

	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

)

func TestWrapCmd(t *testing.T) {
	t.Run("empty-args", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			if !errors.Is(err, errNoOrg) {
				t.Errorf("Expected errNoOrg. Got error: %v", err)
			}
		} else {
			t.Errorf("Should fail with neither --project nor --org")
		}
	})

	t.Run("both-args", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{"--org=test-org", "--project=example-project"})
		if err := cmd.Execute(); err != nil {
			if !errors.Is(err, errOrgAndProject) {
				t.Errorf("Expected errOrgAndProject. Got error: %v", err)
			}
		} else {
			t.Errorf("Should fail with both --project and --org")
		}
	})

	t.Run("project-only", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "" {
					t.Errorf("Expect org to be empty. Instead got: %q", orgName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--project=example-project"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-simple", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: auth.EnvStaging})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)
				envName := vi.GetString(KeyEnvironment)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "otherorg" {
					t.Errorf("Expect org to be otherorg. Instead got: %q", orgName)
				}

				if envName != auth.EnvStaging {
					t.Errorf("Expected env to be %q. Got: %q", auth.EnvStaging, envName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-explicit-env-overrides-stored", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: auth.EnvStaging})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				if got := vi.GetString(KeyEnvironment); got != auth.EnvDev {
					t.Errorf("Expected explicit env %q to win, got %q", auth.EnvDev, got)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg", "--env=dev"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-invalid-stored-env-falls-back-to-project-index", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: "bogus"})
		if err := authStore.SetProjectEnv("example-project", auth.EnvDev); err != nil {
			t.Fatalf("SetProjectEnv() failed: %v", err)
		}

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				if got := vi.GetString(KeyEnvironment); got != auth.EnvDev {
					t.Errorf("Expected fallback env %q, got %q", auth.EnvDev, got)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-complex", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "intrinsic@example-project"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic@example-project"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})
	t.Run("org-env", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "intrinsic@example-project"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		t.Setenv("INTRINSIC_ORG", "intrinsic@example-project")

		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("no-such-org", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic@example-project"})
		// We expect an error here!
		if err := cmd.Execute(); err != nil {
			var orgErr *ErrOrgNotFound
			if !errors.As(err, &orgErr) {
				t.Errorf("Expected ErrOrgNotFound. Got error: %v", err)
			}
		} else {
			t.Errorf("Expected error during test-run")
		}
	})

	t.Run("subcommand", func(t *testing.T) {
		t.Parallel()

		called := false
		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{}, vi)
		cmd.AddCommand(&cobra.Command{
			Use: "subcommand",
			Run: func(*cobra.Command, []string) {
				called = true
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "" {
					t.Errorf("Expect org to be empty. Instead got: %q", orgName)
				}
			},
		})

		cmd.SetArgs([]string{"--project=example-project", "subcommand"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}

		if !called {
			t.Errorf("Expected subcommand to be called")
		}
	})
}

func TestWrapCmdOptional(t *testing.T) {
	t.Run("empty-args", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				if got := vi.GetString(KeyProject); got != "" {
					t.Errorf("Expected project to be empty. Got: %q", got)
				}
				if got := vi.GetString(KeyOrganization); got != "" {
					t.Errorf("Expected org to be empty. Got: %q", got)
				}
			},
		}, vi)

		cmd.SetArgs([]string{})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("both-args", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{"--org=test-org", "--project=example-project"})
		if err := cmd.Execute(); err != nil {
			if !errors.Is(err, errOrgAndProject) {
				t.Errorf("Expected errOrgAndProject. Got error: %v", err)
			}
		} else {
			t.Errorf("Should fail with both --project and --org")
		}
	})

	t.Run("project-only", func(t *testing.T) {
		t.Parallel()

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "" {
					t.Errorf("Expect org to be empty. Instead got: %q", orgName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--project=example-project"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-simple", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: auth.EnvStaging})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)
				envName := vi.GetString(KeyEnvironment)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "otherorg" {
					t.Errorf("Expect org to be otherorg. Instead got: %q", orgName)
				}

				if envName != auth.EnvStaging {
					t.Errorf("Expected env to be %q. Got: %q", auth.EnvStaging, envName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-explicit-env-overrides-stored", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: auth.EnvStaging})

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				if got := vi.GetString(KeyEnvironment); got != auth.EnvDev {
					t.Errorf("Expected explicit env %q to win, got %q", auth.EnvDev, got)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg", "--env=dev"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-invalid-stored-env-falls-back-to-project-index", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "otherorg", Environment: "bogus"})
		if err := authStore.SetProjectEnv("example-project", auth.EnvDev); err != nil {
			t.Fatalf("SetProjectEnv() failed: %v", err)
		}

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				if got := vi.GetString(KeyEnvironment); got != auth.EnvDev {
					t.Errorf("Expected fallback env %q, got %q", auth.EnvDev, got)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=otherorg"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-simple-resolve-single", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "intrinsic@example-project"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-simple-resolve-ambiguous", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "project-1", Organization: "intrinsic@project-1"})
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "project-2", Organization: "intrinsic@project-2"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic"})
		err := cmd.Execute()
		if err == nil {
			t.Errorf("Expected ambiguity error but got nil")
		} else if !strings.Contains(err.Error(), "ambiguous") {
			t.Errorf("Expected ambiguity error, got: %v", err)
		}
	})

	t.Run("org-fully-qualified-fallback", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "intrinsic"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic@example-project"})
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-fully-qualified-fallback-mismatch", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "other-project", Organization: "intrinsic"})

		vi := viper.New()
		cmd := WrapCmd(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				t.Errorf("Did not expect Run to be called")
			},
		}, vi)

		cmd.SetArgs([]string{"--org=intrinsic@example-project"})
		err := cmd.Execute()
		if err == nil {
			t.Errorf("Expected error but got nil")
		}
	})

	t.Run("org-env", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "example-project", Organization: "intrinsic@example-project"})

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "example-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		t.Setenv("INTRINSIC_ORG", "intrinsic@example-project")
		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})

	t.Run("org-env-flag-order-of-precedence", func(t *testing.T) {
		// This one cannot be run in parallel as it touches the authStore
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "flag-project", Organization: "intrinsic@flag-project"})
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "env-project", Organization: "intrinsic@env-project"})

		vi := viper.New()
		cmd := WrapCmdOptional(&cobra.Command{
			Run: func(*cobra.Command, []string) {
				projectName := vi.GetString(KeyProject)
				orgName := vi.GetString(KeyOrganization)

				if projectName != "flag-project" {
					t.Errorf("Expected project to be example-project. Got: %q", projectName)
				}

				if orgName != "intrinsic" {
					t.Errorf("Expect org to be intrinsic. Instead got: %q", orgName)
				}
			},
		}, vi)

		t.Setenv("INTRINSIC_ORG", "intrinsic@env-project")
		cmd.SetArgs([]string{"--org=intrinsic@flag-project"})

		if err := cmd.Execute(); err != nil {
			t.Errorf("Unexpected error during test-run: %v", err)
		}
	})
}

func TestEditDistance(t *testing.T) {
	testCases := []struct {
		name     string
		left     string
		right    string
		expected int
	}{
		{
			name:     "empty",
			left:     "",
			right:    "",
			expected: 0,
		},
		{
			name:     "simple",
			left:     "simple",
			right:    "simple",
			expected: 0,
		},
		{
			name:     "add",
			left:     "simple",
			right:    "simpler",
			expected: 1,
		},
		{
			name:     "subtract",
			left:     "simple",
			right:    "simpl",
			expected: 1,
		},
		{
			name:     "replaced",
			left:     "simple",
			right:    "siMple",
			expected: 1,
		},
		{
			name:     "swap",
			left:     "simple",
			right:    "smiple",
			expected: 2,
		},
		{
			name:     "unicode",
			left:     "work",
			right:    "wörk",
			expected: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := editDistance(tc.left, tc.right); got != tc.expected {
				t.Errorf("Expected editDistance(%q, %q) = %d, but got %d", tc.left, tc.right, tc.expected, got)
			}
		})
	}
}

func TestWrapCmdEnvFlagHidden(t *testing.T) {
	tests := []struct {
		name string
		wrap func(*cobra.Command, *viper.Viper) *cobra.Command
	}{
		{
			name: "WrapCmd",
			wrap: func(cmd *cobra.Command, v *viper.Viper) *cobra.Command { return WrapCmd(cmd, v) },
		},
		{
			name: "WrapCmdOptional",
			wrap: func(cmd *cobra.Command, v *viper.Viper) *cobra.Command { return WrapCmdOptional(cmd, v) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := tc.wrap(&cobra.Command{Use: "test"}, viper.New())
			flag := cmd.PersistentFlags().Lookup(KeyEnvironment)
			if flag == nil {
				t.Fatalf("expected --%s persistent flag to be registered", KeyEnvironment)
			}
			if !flag.Hidden {
				t.Errorf("expected --%s persistent flag to be hidden", KeyEnvironment)
			}
		})
	}
}

func TestValidateEnvironmentErrors(t *testing.T) {
	tests := []struct {
		desc    string
		env     string
		project string
		wantErr bool
	}{
		{
			desc:    "empty",
			wantErr: false,
		},
		{
			desc:    "prod",
			env:     "prod",
			wantErr: false,
		},
		{
			desc:    "staging",
			env:     "staging",
			wantErr: false,
		},
		{
			desc:    "dev",
			env:     "dev",
			wantErr: false,
		},
		{
			desc:    "invalid",
			env:     "foo",
			wantErr: true,
		},
		{
			desc:    "project with valid env",
			env:     "staging",
			project: "my-customer-test",
			wantErr: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.desc, func(t *testing.T) {
			v := viper.New()
			v.Set(KeyEnvironment, tc.env)
			v.Set(KeyProject, tc.project)
			if err := ValidateEnvironment(v); err != nil {
				if !tc.wantErr {
					t.Errorf("Expected no error, but got %v", err)
				}
			} else if tc.wantErr {
				t.Errorf("Expected error, but got nil")
			}
		})
	}
}

func TestParseOrg(t *testing.T) {
	tests := []struct {
		input       string
		wantOrg     string
		wantProject string
	}{
		{input: "myorg@myproject", wantOrg: "myorg", wantProject: "myproject"},
		{input: "intrinsic@xfa-prod-left-leather", wantOrg: "intrinsic", wantProject: "xfa-prod-left-leather"},
		{input: "myorg", wantOrg: "myorg", wantProject: ""},
		{input: "myorg@", wantOrg: "myorg", wantProject: ""},
		{input: "", wantOrg: "", wantProject: ""},
	}

	for _, tc := range tests {
		gotOrg, gotProject := ParseOrg(tc.input)
		if gotOrg != tc.wantOrg || gotProject != tc.wantProject {
			t.Errorf("ParseOrg(%q) = (%q, %q), want (%q, %q)", tc.input, gotOrg, gotProject, tc.wantOrg, tc.wantProject)
		}
	}
}

func TestResolveOrgAndProject(t *testing.T) {
	t.Run("qualified org@project", func(t *testing.T) {
		org, proj, err := ResolveOrgAndProject("target-org@target-project")
		if err != nil {
			t.Fatalf("ResolveOrgAndProject failed: %v", err)
		}
		if org != "target-org" || proj != "target-project" {
			t.Errorf("got (%q, %q), want (target-org, target-project)", org, proj)
		}
	})

	t.Run("stored short org", func(t *testing.T) {
		authStore = authtest.NewStoreForTest(t)
		authStore.WriteOrgInfo(&auth.OrgInfo{Project: "stored-project", Organization: "target-org"})

		org, proj, err := ResolveOrgAndProject("target-org")
		if err != nil {
			t.Fatalf("ResolveOrgAndProject failed: %v", err)
		}
		if org != "target-org" || proj != "stored-project" {
			t.Errorf("got (%q, %q), want (target-org, stored-project)", org, proj)
		}
	})

	t.Run("empty org", func(t *testing.T) {
		if _, _, err := ResolveOrgAndProject(""); err == nil {
			t.Errorf("expected error for empty org, got nil")
		}
	})
}

func TestProjectFromOrg(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "myorg@myproject", want: "myproject"},
		{input: "intrinsic@xfa-prod-left-leather", want: "xfa-prod-left-leather"},
		{input: "myorg", want: ""},
		{input: "myorg@", want: ""},
		{input: "", want: ""},
	}

	for _, tc := range tests {
		if got := ProjectFromOrg(tc.input); got != tc.want {
			t.Errorf("ProjectFromOrg(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestGetProject(t *testing.T) {
	t.Run("from cmd flag project", func(t *testing.T) {
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().String(KeyProject, "flag-project", "")
		got := GetProject(cmd, nil)
		if got != "flag-project" {
			t.Errorf("GetProject() = %q, want %q", got, "flag-project")
		}
	})

	t.Run("from cmd flag org", func(t *testing.T) {
		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().String(KeyOrganization, "org@org-project", "")
		got := GetProject(cmd, nil)
		if got != "org-project" {
			t.Errorf("GetProject() = %q, want %q", got, "org-project")
		}
	})

	t.Run("from args --project=", func(t *testing.T) {
		got := GetProject(nil, []string{"--project=arg-project"})
		if got != "arg-project" {
			t.Errorf("GetProject() = %q, want %q", got, "arg-project")
		}
	})

	t.Run("from args --project value", func(t *testing.T) {
		got := GetProject(nil, []string{"--project", "arg-project"})
		if got != "arg-project" {
			t.Errorf("GetProject() = %q, want %q", got, "arg-project")
		}
	})

	t.Run("from args -p value", func(t *testing.T) {
		got := GetProject(nil, []string{"-p", "arg-project"})
		if got != "arg-project" {
			t.Errorf("GetProject() = %q, want %q", got, "arg-project")
		}
	})

	t.Run("from args --org=org@project", func(t *testing.T) {
		got := GetProject(nil, []string{"--org=myorg@arg-project"})
		if got != "arg-project" {
			t.Errorf("GetProject() = %q, want %q", got, "arg-project")
		}
	})

	t.Run("from args --org org@project", func(t *testing.T) {
		got := GetProject(nil, []string{"--org", "myorg@arg-project"})
		if got != "arg-project" {
			t.Errorf("GetProject() = %q, want %q", got, "arg-project")
		}
	})

	t.Run("from INTRINSIC_PROJECT env", func(t *testing.T) {
		t.Setenv("INTRINSIC_PROJECT", "env-project")
		got := GetProject(nil, nil)
		if got != "env-project" {
			t.Errorf("GetProject() = %q, want %q", got, "env-project")
		}
	})

	t.Run("from INTRINSIC_ORG env", func(t *testing.T) {
		t.Setenv("INTRINSIC_ORG", "myorg@env-project")
		got := GetProject(nil, nil)
		if got != "env-project" {
			t.Errorf("GetProject() = %q, want %q", got, "env-project")
		}
	})

	t.Run("empty when not found", func(t *testing.T) {
		got := GetProject(nil, []string{"status"})
		if got != "" {
			t.Errorf("GetProject() = %q, want empty string", got)
		}
	})
}

func TestQualifiedOrg(t *testing.T) {
	tests := []struct {
		projectName string
		orgName     string
		want        string
	}{
		{projectName: "", orgName: "", want: ""},
		{projectName: "myproject", orgName: "", want: "intrinsic@myproject"},
		{projectName: "", orgName: "myorg", want: "myorg"},
		{projectName: "myproject", orgName: "myorg", want: "myorg@myproject"},
	}

	for _, tc := range tests {
		if got := QualifiedOrg(tc.projectName, tc.orgName); got != tc.want {
			t.Errorf("QualifiedOrg(%q, %q) = %q, want %q", tc.projectName, tc.orgName, got, tc.want)
		}
	}
}
