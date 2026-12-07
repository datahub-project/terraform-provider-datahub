// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahubtesting

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// lastReleaseVersion is the release the backward-compatibility tests below
// start from. Bump it when a newer release supersedes it.
const lastReleaseVersion = "0.30.0"

// UpgradeFromLastReleaseSteps applies cfg with the last published provider,
// then plans the same configuration with this build. An empty plan proves
// that state written by the release still decodes, refreshes and matches the
// configuration without a diff. Callers must NeutralizeDevOverride first, or
// both steps run this build.
func UpgradeFromLastReleaseSteps(cfg string, devFactories map[string]func() (tfprotov6.ProviderServer, error)) []resource.TestStep {
	return []resource.TestStep{
		{
			ExternalProviders: map[string]resource.ExternalProvider{
				"datahub": {Source: "datahub-project/datahub", VersionConstraint: lastReleaseVersion},
			},
			Config: cfg,
		},
		{
			ProtoV6ProviderFactories: devFactories,
			Config:                   cfg,
			PlanOnly:                 true,
		},
	}
}

// MetadataTestUpgradeConfig is a datahub_metadata_test as 0.30.0 accepted it.
func MetadataTestUpgradeConfig(testID string) string {
	return metadataTestScheduleConfig(testID, "  description = \"Every dataset must have an owner.\"\n")
}

// LabelTargetsUpgradeConfig holds every entity type datahub_entity_tags and
// datahub_entity_glossary_terms accept, with a datahub_entity_ownership on
// each, as 0.30.0 accepted them. The label resources share these entities'
// tag and term aspects, so this pins that adding them changed nothing for
// configurations that do not use them.
func LabelTargetsUpgradeConfig(prefix string) string {
	return providerBlock + fmt.Sprintf(`
resource "datahub_ownership_type" "t" {
  type_id = "%[1]s-type"
  name    = "Upgrade Ownership Type"
}

resource "datahub_corp_group" "owner" {
  group_id = "%[1]s-owner"
  name     = "Upgrade Owner"
}

resource "datahub_glossary_node" "gn" {
  node_id = "%[1]s-node"
  name    = "Upgrade Node"
}

resource "datahub_glossary_term" "gt" {
  term_id = "%[1]s-term"
  name    = "Upgrade Term"
}

resource "datahub_data_product" "dp" {
  data_product_id = "%[1]s-product"
  name            = "Upgrade Product"
}

resource "datahub_entity_ownership" "on_term" {
  entity_urn = datahub_glossary_term.gt.urn
  owner      = [{ owner_urn = datahub_corp_group.owner.urn, ownership_type_urn = datahub_ownership_type.t.urn }]
}

resource "datahub_entity_ownership" "on_node" {
  entity_urn = datahub_glossary_node.gn.urn
  owner      = [{ owner_urn = datahub_corp_group.owner.urn, ownership_type_urn = datahub_ownership_type.t.urn }]
}

resource "datahub_entity_ownership" "on_product" {
  entity_urn = datahub_data_product.dp.urn
  owner      = [{ owner_urn = datahub_corp_group.owner.urn, ownership_type_urn = datahub_ownership_type.t.urn }]
}

resource "datahub_entity_ownership" "on_group" {
  entity_urn = datahub_corp_group.owner.urn
  owner      = [{ owner_urn = datahub_corp_group.owner.urn, ownership_type_urn = datahub_ownership_type.t.urn }]
}
`, prefix)
}
