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
	"strings"
)

// Term relationship types accepted by the addRelatedTerms/removeRelatedTerms
// mutations, verbatim from the GraphQL TermRelationshipType enum.
//
// isA and hasA exist on every DataHub instance. The rest are added to the enum
// by DataHub Cloud (they are absent from open-source DataHub), and an instance
// without them rejects the value during enum coercion, before the resolver
// runs. See UnsupportedRelationshipTypeError.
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

// TermRelationshipTypes returns the relationship types the client accepts
// (for validator and error messages), core types first.
func TermRelationshipTypes() []string {
	return []string{
		TermRelationshipIsA,
		TermRelationshipHasA,
		TermRelationshipIsRelatedTo,
		TermRelationshipSynonymOf,
		TermRelationshipAntonymOf,
		TermRelationshipTranslatesTo,
		TermRelationshipHasValue,
	}
}

// IsCloudOnlyTermRelationshipType reports whether a relationship type exists
// only in DataHub Cloud's TermRelationshipType enum.
func IsCloudOnlyTermRelationshipType(relationshipType string) bool {
	return relationshipType != TermRelationshipIsA && relationshipType != TermRelationshipHasA && isTermRelationshipType(relationshipType)
}

func isTermRelationshipType(relationshipType string) bool {
	for _, t := range TermRelationshipTypes() {
		if t == relationshipType {
			return true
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

func (e *UnsupportedRelationshipTypeError) Unwrap() error { return ErrFieldUnsupportedByInstance }

// unsupportedRelationshipType translates an enum-coercion rejection of a
// Cloud-only relationship type. It matches only a message that names the enum
// or the value we sent: graphql-java's exact phrasing for a bad enum value
// varies by error class, and naming the value is the part safe to rely on
// (see unsupportedInputField for the same reasoning about field names).
func unsupportedRelationshipType(msg, relationshipType string) error {
	if !IsCloudOnlyTermRelationshipType(relationshipType) {
		return nil
	}
	if strings.Contains(msg, "TermRelationshipType") || strings.Contains(msg, relationshipType) {
		return &UnsupportedRelationshipTypeError{RelationshipType: relationshipType, Message: msg}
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
	if !isTermRelationshipType(relationshipType) {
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
	if rel == nil || !rel.Has(relationshipType, relatedTermURN) {
		return nil // source term or edge already gone
	}

	return c.relatedTermsMutation(ctx, "removeRelatedTerms", termURN, relationshipType, relatedTermURN)
}

// RelatedTerms is the read-shape of a glossary term's glossaryRelatedTerms
// aspect: one list per relationship type, each holding the related terms the
// mutations wrote for that type. The aspect's field names do not match the
// enum values (isA is stored in isRelatedTerms, isRelatedTo in relatedTerms,
// hasValue in values), which is why the mapping lives here and nowhere else.
type RelatedTerms struct {
	IsA          []string // isRelatedTerms: terms this term inherits from ("Inherits" in the UI)
	HasA         []string // hasRelatedTerms: terms this term contains ("Contains" in the UI)
	IsRelatedTo  []string // relatedTerms: general association
	SynonymOf    []string // synonymOf
	AntonymOf    []string // antonymOf
	TranslatesTo []string // translatesTo
	HasValue     []string // values: fixed values of an enumeration-like term
}

// list returns the related terms for a relationship type; an unknown type has
// no list and yields nil.
func (r *RelatedTerms) list(relationshipType string) []string {
	return map[string][]string{
		TermRelationshipIsA:          r.IsA,
		TermRelationshipHasA:         r.HasA,
		TermRelationshipIsRelatedTo:  r.IsRelatedTo,
		TermRelationshipSynonymOf:    r.SynonymOf,
		TermRelationshipAntonymOf:    r.AntonymOf,
		TermRelationshipTranslatesTo: r.TranslatesTo,
		TermRelationshipHasValue:     r.HasValue,
	}[relationshipType]
}

// Has reports whether the given edge is present.
func (r *RelatedTerms) Has(relationshipType, relatedTermURN string) bool {
	if r == nil {
		return false
	}
	for _, u := range r.list(relationshipType) {
		if u == relatedTermURN {
			return true
		}
	}
	return false
}

// glossaryRelatedTermsEntity is the OpenAPI v3 response shape for
// GET /openapi/v3/entity/glossaryterm/{urn}, restricted to the
// glossaryRelatedTerms aspect. Lists an instance does not have are simply
// absent from the JSON, so decoding them is safe on open-source DataHub.
type glossaryRelatedTermsEntity struct {
	URN          string `json:"urn"`
	RelatedTerms *struct {
		Value struct {
			IsRelatedTerms  []string `json:"isRelatedTerms"`
			HasRelatedTerms []string `json:"hasRelatedTerms"`
			RelatedTerms    []string `json:"relatedTerms"`
			SynonymOf       []string `json:"synonymOf"`
			AntonymOf       []string `json:"antonymOf"`
			TranslatesTo    []string `json:"translatesTo"`
			Values          []string `json:"values"`
		} `json:"value"`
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

	out := &RelatedTerms{}
	if entity.RelatedTerms != nil {
		v := entity.RelatedTerms.Value
		out.IsA = v.IsRelatedTerms
		out.HasA = v.HasRelatedTerms
		out.IsRelatedTo = v.RelatedTerms
		out.SynonymOf = v.SynonymOf
		out.AntonymOf = v.AntonymOf
		out.TranslatesTo = v.TranslatesTo
		out.HasValue = v.Values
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
	return rel.Has(relationshipType, relatedTermURN), nil
}
