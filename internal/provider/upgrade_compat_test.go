// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/datahubtesting"
)

// upgradeFromLastRelease runs cfg through UpgradeFromLastReleaseSteps on the
// mock target. These pin schema and state compatibility, not server
// behaviour, so they skip on live targets like the policy upgrade test.
func upgradeFromLastRelease(t *testing.T, cfg func(tg *datahubtesting.Target) string) {
	t.Helper()
	datahubtesting.NeutralizeDevOverride(t)
	tg := datahubtesting.SetupTarget(t)
	if tg.Kind != datahubtesting.TargetMock {
		t.Skip("upgrade test pins schema compatibility, not server behaviour; mock target only")
	}
	resource.Test(t, resource.TestCase{
		Steps: datahubtesting.UpgradeFromLastReleaseSteps(cfg(tg), testAccProtoV6ProviderFactories),
	})
}

// TestAcc_MetadataTest_UpgradeFromLastRelease: schedule and mode are new, so
// a test written by the release must refresh with both null and plan empty.
func TestAcc_MetadataTest_UpgradeFromLastRelease(t *testing.T) {
	upgradeFromLastRelease(t, func(tg *datahubtesting.Target) string {
		return datahubtesting.MetadataTestUpgradeConfig(tg.Name("tfprovider-mdtest-upgrade"))
	})
}

func TestAcc_LabelTargets_UpgradeFromLastRelease(t *testing.T) {
	upgradeFromLastRelease(t, func(tg *datahubtesting.Target) string {
		return datahubtesting.LabelTargetsUpgradeConfig(tg.Name("tfprovider-labels-upgrade"))
	})
}
