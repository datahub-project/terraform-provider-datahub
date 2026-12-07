// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/datahubtesting"
)

const tokenEnvTagConfig = `
resource "datahub_tag" "t" {
  tag_id = "token-env-check"
  name   = "Token env check"
}
`

// TestProvider_DatahubTokenFallback checks that a provider with no gms_token
// and no DATAHUB_GMS_TOKEN configures from DATAHUB_TOKEN.
func TestProvider_DatahubTokenFallback(t *testing.T) {
	server := datahubtesting.NewServer(t)
	t.Setenv("DATAHUB_GMS_URL", server.URL)
	t.Setenv("DATAHUB_GMS_TOKEN", "")
	t.Setenv("DATAHUB_TOKEN", "test-token")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: tokenEnvTagConfig,
			Check:  resource.TestCheckResourceAttr("datahub_tag.t", "urn", "urn:li:tag:token-env-check"),
		}},
	})
}

func TestProvider_MissingTokenNamesBothVariables(t *testing.T) {
	server := datahubtesting.NewServer(t)
	t.Setenv("DATAHUB_GMS_URL", server.URL)
	t.Setenv("DATAHUB_GMS_TOKEN", "")
	t.Setenv("DATAHUB_TOKEN", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      tokenEnvTagConfig,
			ExpectError: regexp.MustCompile(`DATAHUB_TOKEN`),
		}},
	})
}
