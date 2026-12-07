// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahubtesting

import (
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
