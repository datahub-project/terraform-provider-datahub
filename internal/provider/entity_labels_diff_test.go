// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"slices"
	"testing"
)

func TestLabelSetHelpers(t *testing.T) {
	if got := labelsNotIn([]string{"c", "a", "b", "a"}, []string{"b"}); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("labelsNotIn = %v", got)
	}
	// A declared label removed outside Terraform drops out of state, so the
	// next plan re-adds it; an undeclared label on the entity never enters.
	if got := retainPresentLabels([]string{"a", "b"}, []string{"b", "ui-added"}); !slices.Equal(got, []string{"b"}) {
		t.Errorf("retainPresentLabels = %v", got)
	}
}
