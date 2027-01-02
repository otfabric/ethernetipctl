// SPDX-License-Identifier: MIT

package eip

import (
	"testing"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

// A code that does not exist is refused before a file is read, also by a caller that did
// not check the flags.
func TestProjectAcceptUnknown(t *testing.T) {
	if _, err := ProjectValidate(t.Context(), "no/such/file.L5X", config.ProjectValidateConfig{Accept: []string{"typo"}}); codeOf(err) != errs.CodeInvalidValue {
		t.Errorf("validate: %v", err)
	}
	if _, err := (Env{}).ProjectCompare(t.Context(), []string{"no/such/file.L5X", "no/such/file.L5X"}, config.ProjectCompareConfig{Accept: []string{"typo"}}); codeOf(err) != errs.CodeInvalidValue {
		t.Errorf("compare: %v", err)
	}
}
