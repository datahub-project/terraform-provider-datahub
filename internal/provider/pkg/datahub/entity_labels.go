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

// TagURNPrefix is the URN prefix of a tag.
const TagURNPrefix = "urn:li:tag:"

// GlossaryTermURNPrefix is the URN prefix of a glossary term.
const GlossaryTermURNPrefix = glossaryTermURNPrefix

// LabelKind describes one of the two label aspects that datahub_entity_tags
// and datahub_entity_glossary_terms assign to config entities.
type LabelKind struct {
	// Aspect is the DataHub aspect holding the labels.
	Aspect string
	// LabelPrefix is the URN prefix every label must carry.
	LabelPrefix string
	// Noun names a label in diagnostics.
	Noun string
	// targets is the datahub_entity_ownership allowlist narrowed to the entity
	// types that declare Aspect in entity-registry.yml. Every other entity on
	// that allowlist would accept the mutation's validation and then fail
	// ingestion with "Unknown aspect <Aspect> for entity <name>".
	targets []labelTarget

	addMutation    string
	removeMutation string
	inputField     string
}

type labelTarget struct {
	urnPrefix   string
	pathSegment string
	entityType  string
}

// TagLabels is the globalTags aspect, written with batchAddTags and
// batchRemoveTags.
var TagLabels = LabelKind{
	Aspect:      "globalTags",
	LabelPrefix: TagURNPrefix,
	Noun:        "tag",
	targets: []labelTarget{
		{"urn:li:glossaryTerm:", "glossaryterm", "glossaryTerm"},
		{"urn:li:glossaryNode:", "glossarynode", "glossaryNode"},
		{"urn:li:dataProduct:", "dataproduct", "dataProduct"},
		{corpGroupURNPrefix, "corpgroup", "corpGroup"},
	},
	addMutation:    "batchAddTags",
	removeMutation: "batchRemoveTags",
	inputField:     "tagUrns",
}

// GlossaryTermLabels is the glossaryTerms aspect, written with batchAddTerms
// and batchRemoveTerms. Of the config entities this provider manages, only
// data products declare it; glossary terms relate to each other through
// datahub_glossary_term_relationship instead.
var GlossaryTermLabels = LabelKind{
	Aspect:      "glossaryTerms",
	LabelPrefix: GlossaryTermURNPrefix,
	Noun:        "glossary term",
	targets: []labelTarget{
		{"urn:li:dataProduct:", "dataproduct", "dataProduct"},
	},
	addMutation:    "batchAddTerms",
	removeMutation: "batchRemoveTerms",
	inputField:     "termUrns",
}

// SupportedEntityTypes returns the short entity-type names k accepts as targets.
func (k LabelKind) SupportedEntityTypes() []string {
	out := make([]string, len(k.targets))
	for i, t := range k.targets {
		out[i] = t.entityType
	}
	return out
}

// TargetType resolves a target entity URN to its OpenAPI v3 path segment and
// short entity-type name, or explains why the entity cannot carry k's labels.
func (k LabelKind) TargetType(entityURN string) (pathSegment, entityType string, err error) {
	for _, t := range k.targets {
		if strings.HasPrefix(entityURN, t.urnPrefix) && entityURN != t.urnPrefix {
			return t.pathSegment, t.entityType, nil
		}
	}
	supported := strings.Join(k.SupportedEntityTypes(), ", ")
	for _, prefix := range ownershipAssetTypes {
		if strings.HasPrefix(entityURN, prefix) {
			return "", "", fmt.Errorf(
				"entity URN %q is an ingested data asset; assigning %ss to data assets is out of scope "+
					"for this provider, because that metadata belongs to ingestion and to business users "+
					"editing the catalog and every apply would overwrite their edits. Supported target types: %s",
				entityURN, k.Noun, supported)
		}
	}
	for _, t := range ownershipTargets {
		if strings.HasPrefix(entityURN, t.urnPrefix) {
			return "", "", fmt.Errorf(
				"entity URN %q is a %s, which does not declare the DataHub `%s` aspect, so there is "+
					"nothing for %ss to be written to. Supported target types: %s",
				entityURN, t.entityType, k.Aspect, k.Noun, supported)
		}
	}
	return "", "", fmt.Errorf(
		"entity URN %q is not a supported %s assignment target; supported types: %s",
		entityURN, k.Noun, supported)
}

// lockEntityLabels serializes this client's add and remove calls for one
// entity's label aspect. The resolvers read the aspect, edit it and write it
// back without a precondition, so two concurrent calls could each drop the
// other's change; this only guards against this process.
func (c *Client) lockEntityLabels(k LabelKind, entityURN string) func() {
	return c.labelLocks.lock(k.Aspect + "|" + entityURN)
}

// AddEntityLabels adds labelURNs to one entity in a single batchAddTags or
// batchAddTerms call. GraphQL rather than an aspect write, because the
// resolver checks that every label exists and that the caller may edit the
// entity, and refuses the whole batch otherwise; an aspect write would persist
// a dangling label reference. Labels already present are left as they are, as
// are labels added outside Terraform.
func (c *Client) AddEntityLabels(ctx context.Context, k LabelKind, entityURN string, labelURNs []string) error {
	return c.changeEntityLabels(ctx, k, k.addMutation, entityURN, labelURNs)
}

// RemoveEntityLabels removes exactly labelURNs from one entity. Removing a
// label that is not present succeeds.
func (c *Client) RemoveEntityLabels(ctx context.Context, k LabelKind, entityURN string, labelURNs []string) error {
	return c.changeEntityLabels(ctx, k, k.removeMutation, entityURN, labelURNs)
}

func (c *Client) changeEntityLabels(ctx context.Context, k LabelKind, mutation, entityURN string, labelURNs []string) error {
	if c == nil {
		return errors.New("client is nil")
	}
	if len(labelURNs) == 0 {
		return nil
	}
	if _, _, err := k.TargetType(entityURN); err != nil {
		return err
	}

	q := fmt.Sprintf(`
mutation %[1]s($input: %[2]sInput!) {
  %[1]s(input: $input)
}`, mutation, strings.ToUpper(mutation[:1])+mutation[1:])
	body := map[string]any{
		"query": q,
		"variables": map[string]any{
			"input": map[string]any{
				k.inputField: labelURNs,
				"resources":  []map[string]any{{"resourceUrn": entityURN}},
			},
		},
	}

	unlock := c.lockEntityLabels(k, entityURN)
	defer unlock()

	var gqlResp genericGraphQLErrors
	if err := c.doGraphQL(ctx, body, &gqlResp); err != nil {
		return err
	}
	if len(gqlResp.Errors) > 0 {
		return fmt.Errorf("DataHub API error: %s", gqlResp.Errors[0].Message)
	}
	return nil
}

// entityLabelsResponse is the OpenAPI v3 read shape of both label aspects.
// Each key is absent when the aspect was never written.
type entityLabelsResponse struct {
	GlobalTags *struct {
		Value struct {
			Tags []struct {
				Tag string `json:"tag"`
			} `json:"tags"`
		} `json:"value"`
	} `json:"globalTags,omitempty"`
	GlossaryTerms *struct {
		Value struct {
			Terms []struct {
				URN string `json:"urn"`
			} `json:"terms"`
		} `json:"value"`
	} `json:"glossaryTerms,omitempty"`
}

// GetEntityLabels reads the labels of kind k on one entity through the
// strongly-consistent OpenAPI v3 entity endpoint. found is false when the
// entity does not exist; an entity without the aspect has no labels.
func (c *Client) GetEntityLabels(ctx context.Context, k LabelKind, entityURN string) ([]string, bool, error) {
	if c == nil {
		return nil, false, errors.New("client is nil")
	}
	pathSegment, _, err := k.TargetType(entityURN)
	if err != nil {
		return nil, false, err
	}

	path := fmt.Sprintf("/openapi/v3/entity/%s/%s", pathSegment, entityURN)
	req, err := c.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if res.StatusCode >= http.StatusBadRequest {
		respBody, _ := io.ReadAll(res.Body)
		return nil, false, fmt.Errorf("unexpected HTTP %d reading %s for %s: %s", res.StatusCode, k.Aspect, entityURN, respBody)
	}

	var entity entityLabelsResponse
	if err := json.NewDecoder(res.Body).Decode(&entity); err != nil {
		return nil, false, fmt.Errorf("parsing %s response: %w", k.Aspect, err)
	}
	labels := []string{}
	switch {
	case k.Aspect == TagLabels.Aspect && entity.GlobalTags != nil:
		for _, t := range entity.GlobalTags.Value.Tags {
			if t.Tag != "" {
				labels = append(labels, t.Tag)
			}
		}
	case k.Aspect == GlossaryTermLabels.Aspect && entity.GlossaryTerms != nil:
		for _, t := range entity.GlossaryTerms.Value.Terms {
			if t.URN != "" {
				labels = append(labels, t.URN)
			}
		}
	}
	return labels, true, nil
}
