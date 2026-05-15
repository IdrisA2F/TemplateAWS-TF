// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: BUSL-1.1

package e2etest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/internal/addrs"
	"github.com/hashicorp/terraform/internal/e2e"
	"github.com/hashicorp/terraform/internal/getproviders"
)

// providerTamperingFixtureNullProviderVersion must contain a string
// representation of the same version number used for "hashicorp/null" in the
// "provider-tampering-base" fixture.
const providerTamperingFixtureNullProviderVersion = "3.1.0"

// TestProviderTampering tests various ways that the provider plugins in the
// local cache directory might be modified after an initial "terraform init",
// which other Terraform commands which use those plugins should catch and
// report early.
func TestProviderTampering(t *testing.T) {
	// General setup: we'll do a one-off init of a test directory as our
	// starting point, and then we'll clone that result for each test so
	// that we can save the cost of a repeated re-init with the same
	// provider.
	t.Parallel()

	// This test reaches out to releases.hashicorp.com to download the
	// null provider, so it can only run if network access is allowed.
	skipIfCannotAccessNetwork(t)

	fixturePath := filepath.Join("testdata", "provider-tampering-base")
	tf := e2e.NewBinary(t, terraformBin, fixturePath)

	stdout, stderr, err := tf.Run("init")
	if err != nil {
		t.Fatalf("unexpected init error: %s\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "Installing hashicorp/null v") {
		t.Errorf("null provider download message is missing from init output:\n%s", stdout)
		t.Logf("(this can happen if you have a copy of the plugin in one of the global plugin search dirs)")
	}

	seedDir := tf.WorkDir()
	const providerVersion = "3.1.0" // must match the version in the fixture config
	pluginDir := filepath.Join(".terraform", "providers", "registry.terraform.io", "hashicorp", "null", providerVersion, getproviders.CurrentPlatform.String())
	pluginExe := filepath.Join(pluginDir, "terraform-provider-null_v"+providerVersion+"_x5")
	if getproviders.CurrentPlatform.OS == "windows" {
		pluginExe += ".exe" // ugh
	}

	// filepath.Join here to make sure we get the right path separator
	// for whatever OS we're running these tests on.
	providerCacheDir := filepath.Join(".terraform", "providers")

	t.Run("cache dir totally gone", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		err := os.RemoveAll(filepath.Join(workDir, ".terraform"))
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("plan")
		if err == nil {
			t.Fatalf("unexpected plan success\nstdout:\n%s", stdout)
		}
		if want := `registry.terraform.io/hashicorp/null: there is no package for registry.terraform.io/hashicorp/null 3.1.0 cached in ` + providerCacheDir; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `terraform init`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}

		// Running init as suggested resolves the problem
		_, stderr, err = tf.Run("init")
		if err != nil {
			t.Fatalf("unexpected init error: %s\nstderr:\n%s", err, stderr)
		}
		_, stderr, err = tf.Run("plan")
		if err != nil {
			t.Fatalf("unexpected plan error: %s\nstderr:\n%s", err, stderr)
		}
	})
	t.Run("cache dir totally gone, explicit backend", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		err := os.WriteFile(filepath.Join(workDir, "backend.tf"), []byte(localBackendConfig), 0600)
		if err != nil {
			t.Fatal(err)
		}

		err = os.RemoveAll(filepath.Join(workDir, ".terraform"))
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("plan")
		if err == nil {
			t.Fatalf("unexpected plan success\nstdout:\n%s", stdout)
		}
		if want := `Initial configuration of the requested backend "local"`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `terraform init`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}

		// Running init as suggested resolves the problem
		_, stderr, err = tf.Run("init")
		if err != nil {
			t.Fatalf("unexpected init error: %s\nstderr:\n%s", err, stderr)
		}
		_, stderr, err = tf.Run("plan")
		if err != nil {
			t.Fatalf("unexpected plan error: %s\nstderr:\n%s", err, stderr)
		}
	})
	t.Run("null plugin package modified before plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		err := os.WriteFile(filepath.Join(workDir, pluginExe), []byte("tamper"), 0600)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("plan")
		if err == nil {
			t.Fatalf("unexpected plan success\nstdout:\n%s", stdout)
		}
		if want := `registry.terraform.io/hashicorp/null: the cached package for registry.terraform.io/hashicorp/null 3.1.0 (in ` + providerCacheDir + `) does not match any of the checksums recorded in the dependency lock file`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `terraform init`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
	t.Run("version constraint changed in config before plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		err := os.WriteFile(filepath.Join(workDir, "provider-tampering-base.tf"), []byte(`
			terraform {
				required_providers {
					null = {
						source  = "hashicorp/null"
						version = "1.0.0"
					}
				}
			}
		`), 0600)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("plan")
		if err == nil {
			t.Fatalf("unexpected plan success\nstdout:\n%s", stdout)
		}
		if want := `provider registry.terraform.io/hashicorp/null: locked version selection 3.1.0 doesn't match the updated version constraints "1.0.0"`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `terraform init -upgrade`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
	t.Run("lock file modified before plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		// NOTE: We're just emptying out the lock file here because that's
		// good enough for what we're trying to assert. The leaf codepath
		// that generates this family of errors has some different variations
		// of this error message for otehr sorts of inconsistency, but those
		// are tested more thoroughly over in the "configs" package, which is
		// ultimately responsible for that logic.
		err := os.WriteFile(filepath.Join(workDir, ".terraform.lock.hcl"), []byte(``), 0600)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("plan")
		if err == nil {
			t.Fatalf("unexpected plan success\nstdout:\n%s", stdout)
		}
		if want := `provider registry.terraform.io/hashicorp/null: required by this configuration but no version is selected`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `terraform init`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
	t.Run("lock file modified after plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		_, stderr, err := tf.Run("plan", "-out", "tfplan")
		if err != nil {
			t.Fatalf("unexpected plan failure\nstderr:\n%s", stderr)
		}

		err = os.Remove(filepath.Join(workDir, ".terraform.lock.hcl"))
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("apply", "tfplan")
		if err == nil {
			t.Fatalf("unexpected apply success\nstdout:\n%s", stdout)
		}
		if want := `provider registry.terraform.io/hashicorp/null: required by this configuration but no version is selected`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
		if want := `Create a new plan from the updated configuration.`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
	t.Run("plugin cache dir entirely removed after plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		_, stderr, err := tf.Run("plan", "-out", "tfplan")
		if err != nil {
			t.Fatalf("unexpected plan failure\nstderr:\n%s", stderr)
		}

		err = os.RemoveAll(filepath.Join(workDir, ".terraform"))
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("apply", "tfplan")
		if err == nil {
			t.Fatalf("unexpected apply success\nstdout:\n%s", stdout)
		}
		if want := `registry.terraform.io/hashicorp/null: there is no package for registry.terraform.io/hashicorp/null 3.1.0 cached in ` + providerCacheDir; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
	t.Run("null plugin package modified after plan", func(t *testing.T) {
		tf := e2e.NewBinary(t, terraformBin, seedDir)
		workDir := tf.WorkDir()

		_, stderr, err := tf.Run("plan", "-out", "tfplan")
		if err != nil {
			t.Fatalf("unexpected plan failure\nstderr:\n%s", stderr)
		}

		err = os.WriteFile(filepath.Join(workDir, pluginExe), []byte("tamper"), 0600)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, err := tf.Run("apply", "tfplan")
		if err == nil {
			t.Fatalf("unexpected apply success\nstdout:\n%s", stdout)
		}
		if want := `registry.terraform.io/hashicorp/null: the cached package for registry.terraform.io/hashicorp/null 3.1.0 (in ` + providerCacheDir + `) does not match any of the checksums recorded in the dependency lock file`; !strings.Contains(stderr, want) {
			t.Errorf("missing expected error message\nwant substring: %s\ngot:\n%s", want, stderr)
		}
	})
}

const localBackendConfig = `
terraform {
  backend "local" {
    path = "terraform.tfstate"
  }
}
`

// TestProviderCacheJunkDirectory verifies our behavior for if there's already
// a directory present where we'd want to create a provider cache entry, for
// whatever reason: in that case, we want to fail with a clear error so that
// the operator can decide how to fix the problem, rather than either totally
// clobbering whatever was already there or merging the new package contents
// into a pre-existing directory.
//
// One way we could get into this case is if someone has intentionally modified
// something in the provider cache directory to quickly test something and then
// ran "terraform init" again. We prefer to fail in that case to avoid silently
// clobbering whatever modification was made; operator should either delete
// their modified directory or restore it to match the official package before
// continuing.
func TestProviderCacheJunkDirectory(t *testing.T) {
	t.Parallel()

	// This test reaches out to releases.hashicorp.com to download the
	// null provider, so it can only run if network access is allowed.
	skipIfCannotAccessNetwork(t)

	// We have a special case to allow installing into a pre-created empty
	// directory, since someone reading our documentation about directory
	// layout might possibly try to create the empty directory manually first
	// and there's no real harm in accepting that case because an empty
	// directory is easy enough to recreate if that's what the operator really
	// wanted, for some reason. (An empty provider package is never actually
	// valid though, so that would be strange.)
	for _, emptyDir := range []bool{true, false} {
		t.Run(fmt.Sprintf("emptyDir=%#v", emptyDir), func(t *testing.T) {
			// t.Parallel()

			// We reuse the "tampering" test fixture here even though this is a slightly
			// different situation where the potential problem exists before init,
			// rather than being introduced after init already ran.
			fixturePath := filepath.Join("testdata", "provider-tampering-base")
			tf := e2e.NewBinary(t, terraformBin, fixturePath)

			// This test starts with a strange mismatching directory at the location
			// where the null provider package needs to be extracted, meaning that we
			// won't be able to install the provider without clobbering it.
			unexpectedDir := tf.Path(
				".terraform",
				"providers",
				addrs.DefaultProviderRegistryHost.String(),
				"hashicorp",
				"null",
				providerTamperingFixtureNullProviderVersion,
				getproviders.CurrentPlatform.String(),
			)
			err := os.MkdirAll(unexpectedDir, os.ModePerm)
			if err != nil {
				t.Fatalf("failed to make 'unexpected' directory: %s", err)
			}
			if !emptyDir {
				// We'll make a file in the directory just to make it clear that this
				// directory can't possibly match the expected content of the provider
				// package, and so the provider installer definitely can't just try to
				// use this directory as-is without clobbering it.
				err = os.WriteFile(
					filepath.Join(unexpectedDir, "extra.txt"),
					[]byte("this file is not part of the hashicorp/null package"),
					os.ModePerm,
				)
				if err != nil {
					t.Fatalf("failed to make file in the 'unexpected' directory: %s", err)
				}
			}

			// Now we run "terraform init" with the expectation that it should try to
			// install "hashicorp/null" into the same location where we created
			// the directory above. There's no dependency lock file to tell us
			// that the existing directory might be enough to skip installation
			// completely, so this should always attempt installation.
			stdout, stderr, err := tf.Run("init")
			if emptyDir {
				if err != nil {
					t.Fatalf("unexpected failure: %s\n(installing into a preexisting empty directory should be allowed)\n%s\n%s", err, stderr, stdout)
				}
			} else {
				if err == nil {
					t.Fatalf("unexpected success; want error about conflicting cache entry\n%s\n%s", stderr, stdout)
				}
				if want := "does not match the content of the downloaded package"; !strings.Contains(stderr, want) {
					t.Fatalf("stderr missing expected substring %q\n%s", want, stderr)
				}
			}
		})
	}
}

// TestProviderCacheJunkSymlink verifies our behavior for if there's already
// a symlink present where we'd want to create a provider cache entry, for
// whatever reason: in that case, we want to fail with a clear error so that
// the operator can decide how to fix the problem, rather than either totally
// clobbering their symlink or merging the package contents into wherever
// the symlink points.
//
// One way we could get into this case is if someone has intentionally created
// a symlink in their cache directory for provider development or testing
// purposes, and then later ran "terraform init" again. We prefer to fail in that
// case to avoid silently clobbering whatever modification was made; operator
// should either delete their symlink or make sure it refers to a directory
// that matches the expected package contents before continuing.
func TestProviderCacheJunkSymlink(t *testing.T) {
	t.Parallel()

	// This test reaches out to releases.hashicorp.com to download the
	// template and null providers, so it can only run if network access is
	// allowed.
	skipIfCannotAccessNetwork(t)

	// There is a special case to allow installing into a pre-created empty
	// directory which we test in [TestProviderCacheJunkDirectory] above,
	// but that exception does not apply when what we find is a symlink _to_
	// an empty directory: a symlink is only acceptable if it refers to a
	// directory that was already correctly populated, because otherwise we
	// might be writing into an existing empty directory somewhere else in
	// the filesystem that is shared by other processes that expect it to stay
	// empty.
	for _, emptyDir := range []bool{true, false} {
		t.Run(fmt.Sprintf("emptyDir=%#v", emptyDir), func(t *testing.T) {
			t.Parallel()

			// We reuse the "tampering" test fixture here even though this is a slightly
			// different situation where the potential problem exists before init,
			// rather than being introduced after init already ran.
			fixturePath := filepath.Join("testdata", "provider-tampering-base")
			tf := e2e.NewBinary(t, terraformBin, fixturePath)

			// This test starts with an unexpected symlink at the location where the
			// null provider package needs to be extracted, meaning that we won't
			// be able to install the provider without clobbering it.
			targetDir := tf.Path("symlink-target")
			err := os.Mkdir(targetDir, os.ModePerm)
			if err != nil {
				t.Fatalf("failed to make symlink target directory: %s", err)
			}
			if !emptyDir {
				// We'll make a file in the directory just to make it clear that this
				// directory can't possibly match the expected content of the provider
				// package, and so the provider installer definitely can't just try to
				// use this directory as-is without clobbering the symlink.
				err = os.WriteFile(
					filepath.Join(targetDir, "extra.txt"),
					[]byte("this file is not part of the hashicorp/null package"),
					os.ModePerm,
				)
				if err != nil {
					t.Fatalf("failed to make file in the symlink target directory: %s", err)
				}
			}

			unexpectedSymlink := tf.Path(
				".terraform",
				"providers",
				addrs.DefaultProviderRegistryHost.String(),
				"hashicorp",
				"null",
				providerTamperingFixtureNullProviderVersion,
				getproviders.CurrentPlatform.String(),
			)
			symlinkParent := filepath.Dir(unexpectedSymlink)
			err = os.MkdirAll(symlinkParent, os.ModePerm)
			if err != nil {
				t.Fatalf("failed to create parent directory of symlink: %s", err)
			}
			err = os.Symlink(targetDir, unexpectedSymlink)
			if err != nil {
				if runtime.GOOS == "windows" {
					// By default Windows does not allow creation of symlinks, so
					// we'll skip this test to avoid creating false-negative noise
					// for anyone developing Terraform on Windows without their
					// administrator having allowed symlink creation.
					t.Skipf("can't create symlink on this Windows system: %s", err)
				}
				t.Fatalf("failed to make 'unexpected' symlink: %s", err)
			}

			// Now we run "terraform init" with the expectation that it should try to
			// install "hashicorp/null" into the same location where we created
			// the directory above. There's no dependency lock file to tell us
			// that the existing directory might be enough to skip installation
			// completely, so this should always attempt installation.
			stdout, stderr, err := tf.Run("init")
			// Note that unlike [TestProviderCacheJunkDirectory] we expect this
			// one to fail regardless of whether emptyDir is set.
			if err == nil {
				t.Fatalf("unexpected success; want error about conflicting cache entry\n%s\n%s", stderr, stdout)
			}
			if want := "does not match the content of the downloaded package"; !strings.Contains(stderr, want) {
				t.Errorf("stderr missing expected substring %q\n%s", want, stderr)
			}
		})
	}
}
