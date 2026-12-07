// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"errors"
	"strings"
	"testing"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/pkg/datahub"
)

// TestAddRelationshipWriteError pins the diagnostics for an instance that
// lacks a Cloud-only relationship type. The delete case matters most: on
// open-source DataHub an imported isRelatedTo or hasValue edge cannot be
// removed, and without the terraform state rm hint the resource is simply
// stuck.
func TestAddRelationshipWriteError(t *testing.T) {
	unsupported := &datahub.UnsupportedRelationshipTypeError{
		RelationshipType: datahub.TermRelationshipIsRelatedTo,
		Message:          "Invalid input for enum 'TermRelationshipType'. No value found for name 'isRelatedTo'",
	}

	capture := func(err error, deleting bool) (title, detail string) {
		addRelationshipWriteError(func(s, d string) { title, detail = s, d }, err, deleting)
		return title, detail
	}

	t.Run("delete_names_the_way_out", func(t *testing.T) {
		title, detail := capture(unsupported, true)
		if !strings.Contains(title, `"isRelatedTo"`) {
			t.Errorf("title does not name the type: %q", title)
		}
		if !strings.Contains(detail, "terraform state rm") {
			t.Errorf("delete detail does not explain how to recover: %q", detail)
		}
		if !strings.Contains(detail, unsupported.Message) {
			t.Errorf("server message not preserved: %q", detail)
		}
	})

	t.Run("create_does_not_suggest_state_rm", func(t *testing.T) {
		// Nothing was written on a failed create, so there is nothing to forget.
		_, detail := capture(unsupported, false)
		if strings.Contains(detail, "terraform state rm") {
			t.Errorf("create detail suggests state rm: %q", detail)
		}
	})

	t.Run("wrapped_error_is_recognized", func(t *testing.T) {
		title, _ := capture(errors.Join(errors.New("context"), unsupported), true)
		if title == "DataHub API Error" {
			t.Error("wrapped UnsupportedRelationshipTypeError was not recognized")
		}
	})

	t.Run("other_errors_are_passed_through", func(t *testing.T) {
		title, detail := capture(errors.New("boom"), true)
		if title != "DataHub API Error" || detail != "boom" {
			t.Errorf("got (%q, %q), want the generic diagnostic", title, detail)
		}
	})
}
