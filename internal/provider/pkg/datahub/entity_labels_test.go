// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestLabelKindTargetType(t *testing.T) {
	cases := []struct {
		kind    LabelKind
		urn     string
		wantErr string
	}{
		{TagLabels, "urn:li:glossaryTerm:revenue", ""},
		{TagLabels, "urn:li:glossaryNode:finance", ""},
		{TagLabels, "urn:li:dataProduct:orders", ""},
		{TagLabels, "urn:li:corpGroup:platform", ""},
		{TagLabels, "urn:li:domain:finance", "does not declare"},
		{TagLabels, "urn:li:dataset:(urn:li:dataPlatform:hive,db.t,PROD)", "data asset"},
		{TagLabels, "urn:li:somethingElse:x", "not a supported"},
		{GlossaryTermLabels, "urn:li:dataProduct:orders", ""},
		{GlossaryTermLabels, "urn:li:glossaryTerm:revenue", "does not declare"},
		{GlossaryTermLabels, "urn:li:chart:(looker,c1)", "data asset"},
	}
	for _, tc := range cases {
		_, _, err := tc.kind.TargetType(tc.urn)
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s on %s: unexpected error %v", tc.kind.Aspect, tc.urn, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s on %s: error = %v, want one containing %q", tc.kind.Aspect, tc.urn, err, tc.wantErr)
		}
	}
}

// TestChangeEntityLabels checks the mutation name and input shape for each
// kind and direction, and that an empty list makes no call.
func TestChangeEntityLabels(t *testing.T) {
	var query string
	var input map[string]any
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(body, &req)
		query = req.Query
		input, _ = req.Variables["input"].(map[string]any)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer server.Close()
	client := newTestClient(t, server)
	ctx := t.Context()

	if err := client.AddEntityLabels(ctx, TagLabels, "urn:li:glossaryTerm:x", []string{"urn:li:tag:pii"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "batchAddTags(input: $input)") || !strings.Contains(query, "BatchAddTagsInput!") {
		t.Errorf("query = %s", query)
	}
	if tags, _ := input["tagUrns"].([]any); len(tags) != 1 || tags[0] != "urn:li:tag:pii" {
		t.Errorf("input = %v", input)
	}

	if err := client.RemoveEntityLabels(ctx, GlossaryTermLabels, "urn:li:dataProduct:p", []string{"urn:li:glossaryTerm:t"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "batchRemoveTerms(input: $input)") || !strings.Contains(query, "BatchRemoveTermsInput!") {
		t.Errorf("query = %s", query)
	}
	resources, _ := input["resources"].([]any)
	if ref, _ := resources[0].(map[string]any); ref["resourceUrn"] != "urn:li:dataProduct:p" {
		t.Errorf("resources = %v", resources)
	}

	before := calls
	if err := client.RemoveEntityLabels(ctx, TagLabels, "urn:li:glossaryTerm:x", nil); err != nil || calls != before {
		t.Errorf("empty removal made a call or failed: calls %d -> %d, err %v", before, calls, err)
	}
	if err := client.AddEntityLabels(ctx, TagLabels, "urn:li:domain:d", []string{"urn:li:tag:pii"}); err == nil {
		t.Error("expected an unsupported target to be refused before any call")
	}
}

func TestGetEntityLabels(t *testing.T) {
	bodies := map[string]string{
		"/openapi/v3/entity/dataproduct/urn:li:dataProduct:p": `{"urn":"urn:li:dataProduct:p",
			"globalTags":{"value":{"tags":[{"tag":"urn:li:tag:a"}]}},
			"glossaryTerms":{"value":{"terms":[{"urn":"urn:li:glossaryTerm:t1"},{"urn":"urn:li:glossaryTerm:t2"}],"auditStamp":{"time":0,"actor":"urn:li:corpuser:x"}}}}`,
		"/openapi/v3/entity/glossaryterm/urn:li:glossaryTerm:bare": `{"urn":"urn:li:glossaryTerm:bare","glossaryTermKey":{"value":{"name":"bare"}}}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	client := newTestClient(t, server)
	ctx := t.Context()

	tags, found, err := client.GetEntityLabels(ctx, TagLabels, "urn:li:dataProduct:p")
	if err != nil || !found || !slices.Equal(tags, []string{"urn:li:tag:a"}) {
		t.Errorf("tags = %v, found %v, err %v", tags, found, err)
	}
	terms, found, err := client.GetEntityLabels(ctx, GlossaryTermLabels, "urn:li:dataProduct:p")
	if err != nil || !found || !slices.Equal(terms, []string{"urn:li:glossaryTerm:t1", "urn:li:glossaryTerm:t2"}) {
		t.Errorf("terms = %v, found %v, err %v", terms, found, err)
	}
	none, found, err := client.GetEntityLabels(ctx, TagLabels, "urn:li:glossaryTerm:bare")
	if err != nil || !found || len(none) != 0 {
		t.Errorf("entity without the aspect: labels = %v, found %v, err %v", none, found, err)
	}
	_, found, err = client.GetEntityLabels(ctx, TagLabels, "urn:li:glossaryTerm:missing")
	if err != nil || found {
		t.Errorf("missing entity: found %v, err %v", found, err)
	}
}
