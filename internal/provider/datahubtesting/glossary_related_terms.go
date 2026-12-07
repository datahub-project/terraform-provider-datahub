// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahubtesting

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// mockCloudRelationshipFields maps each relationship type DataHub Cloud adds
// to TermRelationshipType to the glossaryRelatedTerms field the Cloud
// AddRelatedTermsResolver stores it in. Written out here rather than derived
// from the client, so the mock checks the client's mapping instead of echoing it.
var mockCloudRelationshipFields = map[string]string{
	"isRelatedTo":  "relatedTerms",
	"synonymOf":    "synonymOf",
	"antonymOf":    "antonymOf",
	"translatesTo": "translatesTo",
	"hasValue":     "values",
}

// termRelationshipTypeRejection returns graphql-java's variable-coercion error
// for a value the mock's TermRelationshipType enum lacks, or "" if it has it.
// The mock simulates DataHub Cloud, which has all seven, unless
// ossRelationshipTypes leaves only isA and hasA.
func (s *mockServer) termRelationshipTypeRejection(relationshipType string) string {
	s.mu.Lock()
	oss := s.ossRelationshipTypes
	s.mu.Unlock()
	_, cloudOnly := mockCloudRelationshipFields[relationshipType]
	if relationshipType == "isA" || relationshipType == "hasA" || (cloudOnly && !oss) {
		return ""
	}
	return fmt.Sprintf("Variable 'input' has an invalid value: Invalid input for enum "+
		"'TermRelationshipType'. No value found for name '%s'", relationshipType)
}

// handleOSSRelationshipTypes serves /test-control/oss-relationship-types:
// POST makes the enum open-source DataHub's (isA and hasA only), DELETE
// restores Cloud's. Stored lists are untouched, as on an OSS instance whose
// glossary was written by YAML ingestion.
func (s *mockServer) handleOSSRelationshipTypes(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Method {
	case http.MethodPost:
		s.ossRelationshipTypes = true
	case http.MethodDelete:
		s.ossRelationshipTypes = false
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// relatedList returns the term's list for a relationship type (nil if never
// written).
func (t *mockGlossaryTerm) relatedList(relationshipType string) []string {
	switch relationshipType {
	case "isA":
		return t.IsRelatedTerms
	case "hasA":
		return t.HasRelatedTerms
	}
	return t.CloudRelatedTerms[mockCloudRelationshipFields[relationshipType]]
}

// setRelatedList replaces the term's list for a relationship type.
func (t *mockGlossaryTerm) setRelatedList(relationshipType string, list []string) {
	switch relationshipType {
	case "isA":
		t.IsRelatedTerms = list
	case "hasA":
		t.HasRelatedTerms = list
	default:
		if t.CloudRelatedTerms == nil {
			t.CloudRelatedTerms = map[string][]string{}
		}
		t.CloudRelatedTerms[mockCloudRelationshipFields[relationshipType]] = list
	}
}

// hasAnyRelatedTerms reports whether the term has a glossaryRelatedTerms
// aspect at all, i.e. whether any list has ever been written.
func (t *mockGlossaryTerm) hasAnyRelatedTerms() bool {
	if t.IsRelatedTerms != nil || t.HasRelatedTerms != nil {
		return true
	}
	for _, list := range t.CloudRelatedTerms {
		if list != nil {
			return true
		}
	}
	return false
}

// relatedTermsInput extracts the RelatedTermsInput fields from the mutation
// variables: {urn, termUrns, relationshipType}.
func relatedTermsInput(variables map[string]any) (urn string, termURNs []string, relationshipType string) {
	input, _ := variables["input"].(map[string]any)
	urn, _ = input["urn"].(string)
	relationshipType, _ = input["relationshipType"].(string)
	raw, _ := input["termUrns"].([]any)
	for _, t := range raw {
		if s, ok := t.(string); ok {
			termURNs = append(termURNs, s)
		}
	}
	return urn, termURNs, relationshipType
}

// relatedTermsGraphQLError writes a GraphQL-level error, matching the real
// server's response shape for a failed related-terms mutation.
func relatedTermsGraphQLError(w http.ResponseWriter, mutationName, message string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"errors": []map[string]any{{"message": message}},
		"data":   map[string]any{mutationName: nil},
	})
}

// validateRelatedTermsSource mirrors the resolver's source-term checks: the
// URN must be a glossaryTerm and must exist. Returns the stored term's map key
// and false (with the error already written) on failure. Caller holds s.mu.
func (s *mockServer) validateRelatedTermsSource(w http.ResponseWriter, mutationName, urn string) (string, bool) {
	id := strings.TrimPrefix(urn, "urn:li:glossaryTerm:")
	_, exists := s.glossaryTerms[id]
	if !strings.HasPrefix(urn, "urn:li:glossaryTerm:") || !exists {
		relatedTermsGraphQLError(w, mutationName,
			fmt.Sprintf("Failed to update %s. %s either does not exist or is not a glossaryTerm.", urn, urn))
		return "", false
	}
	return id, true
}

// handleAddRelatedTerms implements the addRelatedTerms mutation from the
// GraphQL schema and the AddRelatedTermsResolver, not from what the provider's
// client happens to send: relationshipType must be a TermRelationshipType enum
// value, the source must be an existing glossaryTerm, and every target must be
// an existing glossaryTerm distinct from the source. The edge is appended to
// the source term's isRelatedTerms/hasRelatedTerms list, deduplicated -- the
// real resolver skips already-present targets. No inverse edge is written on
// the target term, matching the server.
func (s *mockServer) handleAddRelatedTerms(w http.ResponseWriter, variables map[string]any) {
	const mutationName = "addRelatedTerms"
	urn, termURNs, relationshipType := relatedTermsInput(variables)

	if msg := s.termRelationshipTypeRejection(relationshipType); msg != "" {
		// The real server rejects this during enum coercion, before the resolver.
		relatedTermsGraphQLError(w, mutationName, msg)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.validateRelatedTermsSource(w, mutationName, urn)
	if !ok {
		return
	}

	for _, target := range termURNs {
		switch {
		case target == urn:
			relatedTermsGraphQLError(w, mutationName,
				fmt.Sprintf("Failed to update %s. Tried to create related term with itself.", urn))
			return
		case !strings.HasPrefix(target, "urn:li:glossaryTerm:"):
			relatedTermsGraphQLError(w, mutationName,
				fmt.Sprintf("Failed to update %s. %s is not a glossaryTerm.", urn, target))
			return
		default:
			if _, exists := s.glossaryTerms[strings.TrimPrefix(target, "urn:li:glossaryTerm:")]; !exists {
				relatedTermsGraphQLError(w, mutationName,
					fmt.Sprintf("Failed to update %s. %s does not exist.", urn, target))
				return
			}
		}
	}

	t := s.glossaryTerms[id]
	list := t.relatedList(relationshipType)
	for _, target := range termURNs {
		if !contains(list, target) {
			list = append(list, target)
		}
	}
	t.setRelatedList(relationshipType, list)
	s.glossaryTerms[id] = t

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{mutationName: true},
	})
}

// handleRemoveRelatedTerms implements the removeRelatedTerms mutation from the
// RemoveRelatedTermsResolver, including its failure mode when nothing is there
// to remove: the real resolver errors when the source term has no
// glossaryRelatedTerms aspect at all, and separately when the requested type's
// list is unset. Keeping those errors in the mock is what proves the provider's
// read-before-remove idempotence guard is actually needed and exercised.
func (s *mockServer) handleRemoveRelatedTerms(w http.ResponseWriter, variables map[string]any) {
	const mutationName = "removeRelatedTerms"
	urn, termURNs, relationshipType := relatedTermsInput(variables)

	if msg := s.termRelationshipTypeRejection(relationshipType); msg != "" {
		relatedTermsGraphQLError(w, mutationName, msg)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.validateRelatedTermsSource(w, mutationName, urn)
	if !ok {
		return
	}

	t := s.glossaryTerms[id]
	if !t.hasAnyRelatedTerms() {
		relatedTermsGraphQLError(w, mutationName,
			fmt.Sprintf("Related Terms for this Urn do not exist: %s", urn))
		return
	}

	list := t.relatedList(relationshipType)
	if list == nil {
		relatedTermsGraphQLError(w, mutationName,
			"Failed to remove from GlossaryRelatedTerms as they do not exist for this Glossary Term")
		return
	}

	filtered := list[:0:0]
	for _, u := range list {
		if !contains(termURNs, u) {
			filtered = append(filtered, u)
		}
	}
	// Keep an emptied list non-nil: the real aspect retains an empty array,
	// distinct from an aspect that never had the list.
	if filtered == nil {
		filtered = []string{}
	}
	t.setRelatedList(relationshipType, filtered)
	s.glossaryTerms[id] = t

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{mutationName: true},
	})
}
