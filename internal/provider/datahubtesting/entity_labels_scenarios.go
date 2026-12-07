// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahubtesting

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/pkg/datahub"
)

func labelClient() (*datahub.Client, error) {
	c, err := datahub.NewClient(os.Getenv("DATAHUB_GMS_URL"), os.Getenv("DATAHUB_GMS_TOKEN"))
	if err != nil {
		return nil, fmt.Errorf("building DataHub client: %w", err)
	}
	return c, nil
}

// CheckLabelsOnEntity checks that every label in present is on the entity and
// none in absent is.
func CheckLabelsOnEntity(kind datahub.LabelKind, entityURN string, present, absent []string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		client, err := labelClient()
		if err != nil {
			return err
		}
		got, found, err := client.GetEntityLabels(context.Background(), kind, entityURN)
		if err != nil {
			return fmt.Errorf("reading %s of %s: %w", kind.Aspect, entityURN, err)
		}
		if !found {
			return fmt.Errorf("entity %s not found", entityURN)
		}
		for _, l := range present {
			if !slices.Contains(got, l) {
				return fmt.Errorf("%s %s missing from %s (has %v)", kind.Noun, l, entityURN, got)
			}
		}
		for _, l := range absent {
			if slices.Contains(got, l) {
				return fmt.Errorf("%s %s still on %s", kind.Noun, l, entityURN)
			}
		}
		return nil
	}
}

// AddLabelOutOfBand assigns a label through DataHub's own mutation, standing
// in for an edit in the DataHub UI. It works against a live instance too.
func AddLabelOutOfBand(kind datahub.LabelKind, entityURN, labelURN string) {
	client, err := labelClient()
	if err != nil {
		panic(err)
	}
	if err := client.AddEntityLabels(context.Background(), kind, entityURN, []string{labelURN}); err != nil {
		panic(fmt.Sprintf("AddLabelOutOfBand: adding %s to %s: %v", labelURN, entityURN, err))
	}
}

// EntityLabelsCheckDestroy verifies no declared label survives destroy on an
// entity that still exists.
func EntityLabelsCheckDestroy(s *terraform.State) error {
	client, err := labelClient()
	if err != nil {
		return err
	}
	kinds := map[string]struct {
		kind datahub.LabelKind
		attr string
	}{
		"datahub_entity_tags":           {datahub.TagLabels, "tag_urns"},
		"datahub_entity_glossary_terms": {datahub.GlossaryTermLabels, "glossary_term_urns"},
	}
	for _, rs := range s.RootModule().Resources {
		k, ok := kinds[rs.Type]
		if !ok {
			continue
		}
		entityURN := rs.Primary.Attributes["entity_urn"]
		got, found, getErr := client.GetEntityLabels(context.Background(), k.kind, entityURN)
		if getErr != nil || !found {
			continue
		}
		for key, v := range rs.Primary.Attributes {
			if regexp.MustCompile(`^`+k.attr+`\.\d+$`).MatchString(key) && slices.Contains(got, v) {
				return fmt.Errorf("%s %s still on %s after destroy", k.kind.Noun, v, entityURN)
			}
		}
	}
	return nil
}

func entityTagsConfig(prefix, tagsResource string) string {
	return providerBlock + fmt.Sprintf(`
resource "datahub_glossary_term" "term" {
  term_id = "%[1]s-term"
  name    = "Entity Tags Term"
}

resource "datahub_tag" "a" {
  tag_id = "%[1]s-a"
  name   = "Entity Tags A"
}

resource "datahub_tag" "b" {
  tag_id = "%[1]s-b"
  name   = "Entity Tags B"
}

resource "datahub_tag" "c" {
  tag_id = "%[1]s-c"
  name   = "Entity Tags C"
}
%[2]s`, prefix, tagsResource)
}

func entityTagsResource(tags ...string) string {
	refs := ""
	for i, t := range tags {
		if i > 0 {
			refs += ", "
		}
		refs += "datahub_tag." + t + ".urn"
	}
	return fmt.Sprintf(`
resource "datahub_entity_tags" "term" {
  entity_urn = datahub_glossary_term.term.urn
  tag_urns   = [%s]
}
`, refs)
}

// EntityTagsLifecycleSteps covers create, update (one tag swapped for
// another) and import.
func EntityTagsLifecycleSteps(prefix string) []resource.TestStep {
	const addr = "datahub_entity_tags.term"
	termURN := "urn:li:glossaryTerm:" + prefix + "-term"
	tag := func(s string) string { return "urn:li:tag:" + prefix + "-" + s }
	return []resource.TestStep{
		{
			Config: entityTagsConfig(prefix, entityTagsResource("a", "b")),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.StringExact(termURN)),
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("tag_urns"), knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact(tag("a")), knownvalue.StringExact(tag("b")),
				})),
			},
			Check: CheckLabelsOnEntity(datahub.TagLabels, termURN, []string{tag("a"), tag("b")}, nil),
		},
		{
			Config: entityTagsConfig(prefix, entityTagsResource("b", "c")),
			Check:  CheckLabelsOnEntity(datahub.TagLabels, termURN, []string{tag("b"), tag("c")}, []string{tag("a")}),
		},
		{
			ResourceName:      addr,
			ImportState:       true,
			ImportStateId:     termURN,
			ImportStateVerify: true,
		},
	}
}

// EntityTagsOutOfBandSteps is the merge contract: a tag added outside
// Terraform survives an apply and the resource's destroy.
func EntityTagsOutOfBandSteps(prefix string) []resource.TestStep {
	termURN := "urn:li:glossaryTerm:" + prefix + "-term"
	tag := func(s string) string { return "urn:li:tag:" + prefix + "-" + s }
	return []resource.TestStep{
		{
			Config: entityTagsConfig(prefix, entityTagsResource("a")),
		},
		{
			PreConfig: func() { AddLabelOutOfBand(datahub.TagLabels, termURN, tag("b")) },
			Config:    entityTagsConfig(prefix, entityTagsResource("a", "c")),
			Check:     CheckLabelsOnEntity(datahub.TagLabels, termURN, []string{tag("a"), tag("b"), tag("c")}, nil),
		},
		{
			Config: entityTagsConfig(prefix, ""),
			Check:  CheckLabelsOnEntity(datahub.TagLabels, termURN, []string{tag("b")}, []string{tag("a"), tag("c")}),
		},
	}
}

// EntityTagsFromVariableSteps feeds tag_urns from a variable, so the set is
// unknown until apply time on the first plan of a module-style configuration.
func EntityTagsFromVariableSteps(prefix string) []resource.TestStep {
	termURN := "urn:li:glossaryTerm:" + prefix + "-term"
	tag := "urn:li:tag:" + prefix + "-a"
	return []resource.TestStep{{
		Config: entityTagsConfig(prefix, `
resource "terraform_data" "seed" {
  input = [datahub_tag.a.urn]
}

resource "datahub_entity_tags" "term" {
  entity_urn = datahub_glossary_term.term.urn
  tag_urns   = terraform_data.seed.output
}
`),
		Check: CheckLabelsOnEntity(datahub.TagLabels, termURN, []string{tag}, nil),
	}}
}

// EntityLabelsRejectedTargetSteps expects a plan-time error for entityURN.
func EntityLabelsRejectedTargetSteps(resourceType, attr, labelURN, entityURN string, wantError *regexp.Regexp) []resource.TestStep {
	return []resource.TestStep{{
		Config: providerBlock + fmt.Sprintf(`
resource %q "x" {
  entity_urn = %q
  %s = [%q]
}
`, resourceType, entityURN, attr, labelURN),
		PlanOnly:    true,
		ExpectError: wantError,
	}}
}

func entityGlossaryTermsConfig(prefix, termsResource string) string {
	return providerBlock + fmt.Sprintf(`
resource "datahub_data_product" "dp" {
  data_product_id = "%[1]s-product"
  name            = "Entity Terms Product"
}

resource "datahub_glossary_term" "a" {
  term_id = "%[1]s-a"
  name    = "Entity Terms A"
}

resource "datahub_glossary_term" "b" {
  term_id = "%[1]s-b"
  name    = "Entity Terms B"
}
%[2]s`, prefix, termsResource)
}

// EntityGlossaryTermsLifecycleSteps covers create, a term added outside
// Terraform surviving an update, import, and destroy leaving that term alone.
func EntityGlossaryTermsLifecycleSteps(prefix string) []resource.TestStep {
	const addr = "datahub_entity_glossary_terms.dp"
	dpURN := "urn:li:dataProduct:" + prefix + "-product"
	term := func(s string) string { return "urn:li:glossaryTerm:" + prefix + "-" + s }
	withTerms := func(refs string) string {
		return entityGlossaryTermsConfig(prefix, fmt.Sprintf(`
resource "datahub_entity_glossary_terms" "dp" {
  entity_urn         = datahub_data_product.dp.urn
  glossary_term_urns = [%s]
}
`, refs))
	}
	return []resource.TestStep{
		{
			Config: withTerms("datahub_glossary_term.a.urn, datahub_glossary_term.b.urn"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(addr, tfjsonpath.New("glossary_term_urns"), knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact(term("a")), knownvalue.StringExact(term("b")),
				})),
			},
			Check: CheckLabelsOnEntity(datahub.GlossaryTermLabels, dpURN, []string{term("a"), term("b")}, nil),
		},
		{
			Config: withTerms("datahub_glossary_term.a.urn"),
			Check:  CheckLabelsOnEntity(datahub.GlossaryTermLabels, dpURN, []string{term("a")}, []string{term("b")}),
		},
		{
			ResourceName:      addr,
			ImportState:       true,
			ImportStateId:     dpURN,
			ImportStateVerify: true,
		},
		{
			PreConfig: func() { AddLabelOutOfBand(datahub.GlossaryTermLabels, dpURN, term("b")) },
			Config:    entityGlossaryTermsConfig(prefix, ""),
			Check:     CheckLabelsOnEntity(datahub.GlossaryTermLabels, dpURN, []string{term("b")}, []string{term("a")}),
		},
	}
}
