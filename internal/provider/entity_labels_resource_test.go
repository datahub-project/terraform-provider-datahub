// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/datahubtesting"
)

func TestAcc_EntityTags_Lifecycle(t *testing.T) {
	tg := datahubtesting.SetupTarget(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             datahubtesting.EntityLabelsCheckDestroy,
		Steps:                    datahubtesting.EntityTagsLifecycleSteps(tg.Name("tfprovider-et-life")),
	})
}

// TestAcc_EntityTags_OutOfBandTagSurvives is the merge contract: a tag added
// outside Terraform survives update and destroy.
func TestAcc_EntityTags_OutOfBandTagSurvives(t *testing.T) {
	tg := datahubtesting.SetupTarget(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             datahubtesting.EntityLabelsCheckDestroy,
		Steps:                    datahubtesting.EntityTagsOutOfBandSteps(tg.Name("tfprovider-et-oob")),
	})
}

func TestAcc_EntityTags_FromVariable(t *testing.T) {
	tg := datahubtesting.SetupTarget(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             datahubtesting.EntityLabelsCheckDestroy,
		Steps:                    datahubtesting.EntityTagsFromVariableSteps(tg.Name("tfprovider-et-var")),
	})
}

func TestAcc_EntityGlossaryTerms_Lifecycle(t *testing.T) {
	tg := datahubtesting.SetupTarget(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             datahubtesting.EntityLabelsCheckDestroy,
		Steps:                    datahubtesting.EntityGlossaryTermsLifecycleSteps(tg.Name("tfprovider-egt-life")),
	})
}

func TestAcc_EntityLabels_RejectedTargets(t *testing.T) {
	datahubtesting.SetupTarget(t)
	cases := []struct {
		name, resourceType, attr, label, entity string
		want                                    *regexp.Regexp
	}{
		{"tags on a domain", "datahub_entity_tags", "tag_urns", "urn:li:tag:pii", "urn:li:domain:finance", regexp.MustCompile(`does\s+not\s+declare`)},
		{"tags on a dataset", "datahub_entity_tags", "tag_urns", "urn:li:tag:pii", "urn:li:dataset:(urn:li:dataPlatform:hive,db.t,PROD)", regexp.MustCompile(`ingested data asset`)},
		{"terms on a glossary term", "datahub_entity_glossary_terms", "glossary_term_urns", "urn:li:glossaryTerm:revenue", "urn:li:glossaryTerm:other", regexp.MustCompile(`does\s+not\s+declare`)},
		{"wrong label type", "datahub_entity_tags", "tag_urns", "urn:li:glossaryTerm:revenue", "urn:li:glossaryTerm:other", regexp.MustCompile(`Invalid URN`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    datahubtesting.EntityLabelsRejectedTargetSteps(tc.resourceType, tc.attr, tc.label, tc.entity, tc.want),
			})
		})
	}
}
