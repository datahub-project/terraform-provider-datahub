// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Term relationship types accepted by the addRelatedTerms/removeRelatedTerms
// mutations, verbatim from the GraphQL TermRelationshipType enum.
const (
	TermRelationshipIsA          = "isA"
	TermRelationshipHasA         = "hasA"
	TermRelationshipIsRelatedTo  = "isRelatedTo"
	TermRelationshipSynonymOf    = "synonymOf"
	TermRelationshipAntonymOf    = "antonymOf"
	TermRelationshipTranslatesTo = "translatesTo"
	TermRelationshipHasValue     = "hasValue"
)

const glossaryTermURNPrefix = "urn:li:glossaryTerm:"

// termRelationshipTypes is the single description of every relationship type:
// its enum value, the glossaryRelatedTerms field the server stores it in, and
// whether it exists only in DataHub Cloud. Everything else (the accepted
// values, the Cloud-only check, the read path) is derived from this table, so
// adding a type is one row.
//
// The field names do not follow the enum values (isA is stored in
// isRelatedTerms, isRelatedTo in relatedTerms, hasValue in values), per the
// Add/RemoveRelatedTermsResolver. isA and hasA exist on every instance; the
// rest are added to the enum by DataHub Cloud, and an instance without them
// rejects the value during enum coercion, before the resolver runs (see
// UnsupportedRelationshipTypeError).
var termRelationshipTypes = []struct {
	name        string
	aspectField string
	cloudOnly   bool
}{
	{TermRelationshipIsA, "isRelatedTerms", false},
	{TermRelationshipHasA, "hasRelatedTerms", false},
	{TermRelationshipIsRelatedTo, "relatedTerms", true},
	{TermRelationshipSynonymOf, "synonymOf", true},
	{TermRelationshipAntonymOf, "antonymOf", true},
	{TermRelationshipTranslatesTo, "translatesTo", true},
	{TermRelationshipHasValue, "values", true},
}

// TermRelationshipTypes returns the relationship types the client accepts
// (for validator and error messages), core types first.
func TermRelationshipTypes() []string {
	out := make([]string, 0, len(termRelationshipTypes))
	for _, t := range termRelationshipTypes {
		out = append(out, t.name)
	}
	return out
}

// IsCloudOnlyTermRelationshipType reports whether a relationship type exists
// only in DataHub Cloud's TermRelationshipType enum.
func IsCloudOnlyTermRelationshipType(relationshipType string) bool {
	for _, t := range termRelationshipTypes {
		if t.name == relationshipType {
			return t.cloudOnly
		}
	}
	return false
}

// UnsupportedRelationshipTypeError is returned when the instance's
// TermRelationshipType enum has no such value: open-source DataHub, or a Cloud
// release older than the type. Like UnsupportedFieldError it is reached by
// reading what the server said, never by comparing versions, and it keeps the
// server's message verbatim.
type UnsupportedRelationshipTypeError struct {
	RelationshipType string
	Message          string
}

func (e *UnsupportedRelationshipTypeError) Error() string {
	return fmt.Sprintf(
		"the DataHub instance does not support relationship_type %q. Only isA and hasA are "+
			"available on every instance; the other types require DataHub Cloud, on a release "+
			"recent enough to include them. The server said: %s",
		e.RelationshipType, e.Message,
	)
}

// enumRejectionPhrases are graphql-java's wordings for a value its enum does
// not have: "Invalid input for enum 'X'. No value found for name 'v'" when the
// value arrives as a variable (as ours do), and "... is not a valid 'X'" when it
// arrives as a literal.
var enumRejectionPhrases = []string{"Invalid input for enum", "is not a valid"}

// unsupportedRelationshipType translates an enum-coercion rejection of a
// Cloud-only relationship type. It requires both the enum's name and a
// rejection phrase. Matching the type value alone is not safe: server errors
// echo the term URNs, so an unrelated failure on a term named, say,
// hasValue_codes would be misreported as the instance lacking the type.
func unsupportedRelationshipType(msg, relationshipType string) error {
	if !IsCloudOnlyTermRelationshipType(relationshipType) || !strings.Contains(msg, "TermRelationshipType") {
		return nil
	}
	for _, phrase := range enumRejectionPhrases {
		if strings.Contains(msg, phrase) {
			return &UnsupportedRelationshipTypeError{RelationshipType: relationshipType, Message: msg}
		}
	}
	return nil
}

func validateTermRelationshipInput(termURN, relationshipType, relatedTermURN string) error {
	if termURN == "" || relatedTermURN == "" {
		return errors.New("termURN and relatedTermURN are required")
	}
	if !strings.HasPrefix(termURN, glossaryTermURNPrefix) {
		return fmt.Errorf("termURN %q is not a glossaryTerm URN (expected prefix %q)", termURN, glossaryTermURNPrefix)
	}
	if !strings.HasPrefix(relatedTermURN, glossaryTermURNPrefix) {
		return fmt.Errorf("relatedTermURN %q is not a glossaryTerm URN (expected prefix %q)", relatedTermURN, glossaryTermURNPrefix)
	}
	if termURN == relatedTermURN {
		return errors.New("a glossary term cannot be related to itself")
	}
	if !slices.Contains(TermRelationshipTypes(), relationshipType) {
		return fmt.Errorf("relationshipType %q is not valid; expected one of: %s", relationshipType, strings.Join(TermRelationshipTypes(), ", "))
	}
	return nil
}

// lockTermRelatedTerms serializes glossaryRelatedTerms-aspect writes to a
// single source term within this provider process, returning an unlock
// function (unlock := c.lockTermRelatedTerms(urn); defer unlock()).
//
// AddRelatedTermsResolver / RemoveRelatedTermsResolver perform a non-atomic
// read-modify-write of the source term's single glossaryRelatedTerms aspect
// server-side (getAspectFromEntity then persistAspect), the same shape as
// CAT-2568 for structuredProperties: concurrent writes to the SAME source term
// silently lose edges (last-writer-wins, no error). The provider models each
// relationship as its own resource, so Terraform fires these mutations in
// parallel at its default parallelism; serializing per source-term URN removes
// the race while leaving writes to different terms fully parallel.
func (c *Client) lockTermRelatedTerms(termURN string) func() {
	return c.relatedTermLocks.lock(termURN)
}

// relatedTermsMutation runs addRelatedTerms or removeRelatedTerms for a single
// (source term, relationship type, related term) edge.
func (c *Client) relatedTermsMutation(ctx context.Context, mutationName, termURN, relationshipType, relatedTermURN string) error {
	q := `
mutation ` + mutationName + `($input: RelatedTermsInput!) {
  ` + mutationName + `(input: $input)
}`
	body := map[string]any{
		"query": q,
		"variables": map[string]any{
			"input": map[string]any{
				"urn":              termURN,
				"termUrns":         []string{relatedTermURN},
				"relationshipType": relationshipType,
			},
		},
	}
	var gqlResp genericGraphQLErrors
	if err := c.doGraphQL(ctx, body, &gqlResp); err != nil {
		return err
	}
	if len(gqlResp.Errors) > 0 {
		msg := gqlResp.Errors[0].Message
		if err := unsupportedRelationshipType(msg, relationshipType); err != nil {
			return err
		}
		return fmt.Errorf("DataHub API error: %s", msg)
	}
	return nil
}

// AddRelatedTerm adds one typed relationship edge from a source glossary term
// to a related glossary term via the addRelatedTerms mutation. The edge is
// stored one-sided, on the source term's glossaryRelatedTerms aspect; the
// server writes no inverse edge on the related term. Idempotent: the server
// skips an edge that is already present.
//
// Both terms must already exist; the server rejects the write otherwise
// (unlike most DataHub aspects, related terms are validated referentially at
// write time).
func (c *Client) AddRelatedTerm(ctx context.Context, termURN, relationshipType, relatedTermURN string) error {
	if c == nil {
		return errors.New("client is nil")
	}
	if err := validateTermRelationshipInput(termURN, relationshipType, relatedTermURN); err != nil {
		return err
	}

	// Serialize writes to this source term's glossaryRelatedTerms aspect.
	unlock := c.lockTermRelatedTerms(termURN)
	defer unlock()

	return c.relatedTermsMutation(ctx, "addRelatedTerms", termURN, relationshipType, relatedTermURN)
}

// RemoveRelatedTerm removes one typed relationship edge from a source glossary
// term via the removeRelatedTerms mutation. Idempotent: if the source term or
// the edge is already gone it returns nil without calling the mutation, because
// the server errors when asked to remove from a term whose
// glossaryRelatedTerms aspect (or the type's list within it) does not exist.
func (c *Client) RemoveRelatedTerm(ctx context.Context, termURN, relationshipType, relatedTermURN string) error {
	if c == nil {
		return errors.New("client is nil")
	}
	if err := validateTermRelationshipInput(termURN, relationshipType, relatedTermURN); err != nil {
		return err
	}

	// Serialize writes to this source term's glossaryRelatedTerms aspect.
	unlock := c.lockTermRelatedTerms(termURN)
	defer unlock()

	rel, err := c.GetRelatedTerms(ctx, termURN)
	if err != nil {
		return err
	}
	exists, err := rel.Has(relationshipType, relatedTermURN)
	if err != nil {
		return err
	}
	if !exists {
		return nil // source term or edge already gone
	}

	return c.relatedTermsMutation(ctx, "removeRelatedTerms", termURN, relationshipType, relatedTermURN)
}

// RelatedTerms is the read-shape of a glossary term's glossaryRelatedTerms
// aspect. Each list is decoded only when asked about, so a list one
// relationship type uses cannot fail reads of the others.
type RelatedTerms struct {
	termURN string
	fields  map[string]json.RawMessage
}

// Has reports whether the given edge is present.
func (r *RelatedTerms) Has(relationshipType, relatedTermURN string) (bool, error) {
	if r == nil {
		return false, nil
	}
	field := aspectFieldFor(relationshipType)
	raw, ok := r.fields[field]
	if field == "" || !ok {
		return false, nil
	}
	var urns []string
	if err := json.Unmarshal(raw, &urns); err != nil {
		return false, fmt.Errorf("parsing glossaryRelatedTerms.%s for %s: %w", field, r.termURN, err)
	}
	return slices.Contains(urns, relatedTermURN), nil
}

func aspectFieldFor(relationshipType string) string {
	for _, t := range termRelationshipTypes {
		if t.name == relationshipType {
			return t.aspectField
		}
	}
	return ""
}

// glossaryRelatedTermsEntity is the OpenAPI v3 response shape for
// GET /openapi/v3/entity/glossaryterm/{urn}, restricted to the
// glossaryRelatedTerms aspect. A list the instance does not have is simply
// absent from the JSON, so this is safe on open-source DataHub.
type glossaryRelatedTermsEntity struct {
	URN          string `json:"urn"`
	RelatedTerms *struct {
		Value map[string]json.RawMessage `json:"value"`
	} `json:"glossaryRelatedTerms,omitempty"`
}

// GetRelatedTerms reads a glossary term's glossaryRelatedTerms aspect via the
// strongly-consistent OpenAPI v3 entity endpoint. Returns nil (no error) when
// the term does not exist; a term with no relationships returns an empty
// RelatedTerms.
func (c *Client) GetRelatedTerms(ctx context.Context, termURN string) (*RelatedTerms, error) {
	if c == nil {
		return nil, errors.New("client is nil")
	}
	if !strings.HasPrefix(termURN, glossaryTermURNPrefix) {
		return nil, fmt.Errorf("termURN %q is not a glossaryTerm URN (expected prefix %q)", termURN, glossaryTermURNPrefix)
	}

	path := "/openapi/v3/entity/glossaryterm/" + termURN
	req, err := c.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode >= http.StatusBadRequest {
		respBody, _ := io.ReadAll(res.Body)
		return nil, fmt.Errorf("unexpected HTTP %d reading glossaryRelatedTerms for %s: %s", res.StatusCode, termURN, respBody)
	}

	var entity glossaryRelatedTermsEntity
	if err := json.NewDecoder(res.Body).Decode(&entity); err != nil {
		return nil, fmt.Errorf("parsing glossaryRelatedTerms response: %w", err)
	}

	out := &RelatedTerms{termURN: termURN}
	if entity.RelatedTerms != nil {
		out.fields = entity.RelatedTerms.Value
	}
	return out, nil
}

// RelatedTermExists reports whether the given relationship edge exists on the
// source term, reading via the strongly-consistent OpenAPI v3 entity endpoint.
// A missing source term is reported as "edge does not exist".
func (c *Client) RelatedTermExists(ctx context.Context, termURN, relationshipType, relatedTermURN string) (bool, error) {
	rel, err := c.GetRelatedTerms(ctx, termURN)
	if err != nil {
		return false, err
	}
	return rel.Has(relationshipType, relatedTermURN)
}
