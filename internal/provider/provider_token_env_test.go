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

// The fallback applies only where 0.30.0 failed. An explicit gms_token,
// even an empty one, is still used as is, so DATAHUB_TOKEN cannot change
// which token a working configuration sends.
func TestProvider_DatahubTokenDoesNotOverrideConfiguredToken(t *testing.T) {
	server := datahubtesting.NewServer(t)
	t.Setenv("DATAHUB_GMS_URL", server.URL)
	t.Setenv("DATAHUB_GMS_TOKEN", "")
	t.Setenv("DATAHUB_TOKEN", "test-token")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "datahub" {
  gms_token = ""
}
` + tokenEnvTagConfig,
			ExpectError: regexp.MustCompile(`Missing DataHub GMS Token`),
		}},
	})
}

func TestProvider_MissingTokenErrorUnchanged(t *testing.T) {
	server := datahubtesting.NewServer(t)
	t.Setenv("DATAHUB_GMS_URL", server.URL)
	t.Setenv("DATAHUB_GMS_TOKEN", "")
	t.Setenv("DATAHUB_TOKEN", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      tokenEnvTagConfig,
			ExpectError: regexp.MustCompile(`Missing DataHub GMS Token`),
		}},
	})
}
