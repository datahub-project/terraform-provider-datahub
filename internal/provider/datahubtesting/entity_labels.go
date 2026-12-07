// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahubtesting

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// The mock mirrors BatchAddTagsResolver/BatchAddTermsResolver and their remove
// counterparts: every label must exist (LabelUtils.validateLabels), every
// resource must exist, an add keeps labels already present, and a remove of an
// absent label succeeds. Tags share the globalTags store the default-tags
// tests write through the OpenAPI v3 endpoint, so both paths see one aspect.

// labelResourceExistsLocked reports whether a label-assignment target exists.
// Caller must hold s.mu.
func (s *mockServer) labelResourceExistsLocked(urn string) bool {
	id := func(prefix string) (string, bool) {
		if !strings.HasPrefix(urn, prefix) {
			return "", false
		}
		return strings.TrimPrefix(urn, prefix), true
	}
	if v, ok := id("urn:li:glossaryTerm:"); ok {
		_, found := s.glossaryTerms[v]
		return found
	}
	if v, ok := id("urn:li:glossaryNode:"); ok {
		_, found := s.glossaryNodes[v]
		return found
	}
	if v, ok := id("urn:li:dataProduct:"); ok {
		_, found := s.dataProducts[v]
		return found
	}
	if v, ok := id("urn:li:corpGroup:"); ok {
		_, found := s.groups[v]
		return found
	}
	return false
}

// labelExistsLocked reports whether a tag or glossary term exists. Caller must
// hold s.mu.
func (s *mockServer) labelExistsLocked(urn string) bool {
	if id, ok := strings.CutPrefix(urn, "urn:li:tag:"); ok {
		_, found := s.tags[id]
		return found
	}
	if id, ok := strings.CutPrefix(urn, "urn:li:glossaryTerm:"); ok {
		_, found := s.glossaryTerms[id]
		return found
	}
	return false
}

func (s *mockServer) handleChangeLabels(w http.ResponseWriter, variables map[string]any, mutation string) {
	input, _ := variables["input"].(map[string]any)
	field, store := "tagUrns", s.globalTags
	if strings.Contains(mutation, "Terms") {
		field, store = "termUrns", s.entityTerms
	}
	var labels, resources []string
	for _, l := range asAnySlice(input[field]) {
		if v, ok := l.(string); ok {
			labels = append(labels, v)
		}
	}
	for _, r := range asAnySlice(input["resources"]) {
		ref, _ := r.(map[string]any)
		if v, _ := ref["resourceUrn"].(string); v != "" {
			resources = append(resources, v)
		}
	}
	adding := strings.HasPrefix(mutation, "batchAdd")

	s.mu.Lock()
	if adding {
		for _, l := range labels {
			if !s.labelExistsLocked(l) {
				s.mu.Unlock()
				graphQLError(w, fmt.Sprintf("Failed to validate label with urn %s. Urn does not exist.", l))
				return
			}
		}
	}
	for _, r := range resources {
		if !s.labelResourceExistsLocked(r) {
			s.mu.Unlock()
			graphQLError(w, fmt.Sprintf("Failed to update Resource with urn %s. Entity does not exist.", r))
			return
		}
	}
	for _, r := range resources {
		current := store[r]
		for _, l := range labels {
			has := slices.Contains(current, l)
			switch {
			case adding && !has:
				current = append(current, l)
			case !adding && has:
				current = slices.DeleteFunc(current, func(c string) bool { return c == l })
			}
		}
		store[r] = current
	}
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{mutation: true}})
}

// glossaryTermsAspect returns the OpenAPI v3 glossaryTerms aspect for an
// entity, or nil when it was never written. Takes its own lock.
func (s *mockServer) glossaryTermsAspect(urn string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	terms, ok := s.entityTerms[urn]
	if !ok {
		return nil
	}
	list := make([]map[string]any, 0, len(terms))
	for _, t := range terms {
		list = append(list, map[string]any{"urn": t})
	}
	return map[string]any{"value": map[string]any{"terms": list}}
}

func asAnySlice(v any) []any {
	s, _ := v.([]any)
	return s
}
