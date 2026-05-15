// Copyright IBM Corp. 2014, 2026
// SPDX-License-Identifier: BUSL-1.1
package getproviders

import (
	"testing"
)

func TestEmptyPackageHashV1(t *testing.T) {
	emptyDir := t.TempDir()
	realHash, err := PackageHashV1(PackageLocalDir(emptyDir))
	if err != nil {
		t.Fatalf("failed to calculate hash of empty package: %s", err)
	}
	if realHash != EmptyPackageHashV1 {
		t.Errorf("EmptyPackageHashV1 does not match freshly-calculated hash of empty package\nEmptyPackageHashV1: %s\ncalculated result:  %s", EmptyPackageHashV1, realHash)
	}
}
