// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

// Package targets registers every DataHub import target with the importtarget
// registry. It is the single source of truth for "which resource types can be
// enumerated and imported, and how a URN maps to an import ID".
//
// Import it for its side effects from both consumers:
//
//		import _ "github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget/targets"
//
//	  - the provider (internal/provider) imports it so the enumeration data
//	    sources (data.datahub_domains, ...) and the coverage test see every entry;
//	  - the datahub-tf-extract CLI imports it so bulk enumeration covers the same
//	    set of types the provider supports.
//
// Crucially this package depends only on importtarget and pkg/datahub - never on
// the Terraform plugin framework - so the CLI binary stays free of provider
// runtime dependencies. Previously the registrations lived as per-resource
// init() blocks in package provider (framework-coupled, so the CLI could not
// import them) and were *duplicated* by a hand-maintained list in the CLI's own
// reg package, which silently lagged: the CLI enumerated only 4 of the 18 types
// the provider could actually import. Consolidating here removes that drift.
//
// URN prefixes are inlined as literals (matching the historical CLI reg list)
// rather than referencing the package-provider constants, because those
// constants live in the framework-coupled provider package. Each prefix mirrors
// the corresponding <type>URNPrefix constant in the resource files.
package targets

import (
	"context"
	"fmt"
	"strings"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget"
	"github.com/datahub-project/terraform-provider-datahub/internal/provider/pkg/datahub"
)

func init() {
	// Ordering matters for the CLI's `terraform plan -generate-config-out` pass:
	// datahub_secret's value attribute is Required + WriteOnly, which makes that
	// command exit non-zero as soon as it reaches a secret. Terraform stops
	// generating after the first such error, so every other type must be
	// registered before datahub_secret to have its config block generated.
	// datahub_secret is therefore registered last.

	// --- Enumerable, no Required+WriteOnly attributes ---

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_ingestion_source",
		DataSourceTypeName: "datahub_ingestion_sources",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			return c.ListIngestionSourceURNs(ctx)
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataHubIngestionSource:") },
		OSSCompatible:  true,
		EntityType:     "dataHubIngestionSource",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_connection",
		DataSourceTypeName: "datahub_connections",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			all, err := c.ListConnectionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing connection URNs: %w", err)
			}
			// Skip system and OAuth connections that the provider cannot manage.
			// DataHub Cloud creates internal connections with IDs like
			// "urn_li_corpuser_alice@example.com__urn_li_service_<uuid>" (OAuth)
			// and "__system_teams-0" (system). These have unknown platform types
			// that the datahub_connection resource cannot model, so importing them
			// fails with a provider error and aborts generate-config-out.
			const prefix = "urn:li:dataHubConnection:"
			var filtered []string
			for _, urn := range all {
				id := strings.TrimPrefix(urn, prefix)
				if strings.HasPrefix(id, "urn_li_") || strings.HasPrefix(id, "__") {
					continue
				}
				filtered = append(filtered, urn)
			}
			return filtered, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataHubConnection:") },
		OSSCompatible:  true,
		EntityType:     "dataHubConnection",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
		WriteOnlyAttributes: []string{
			"bigquery.private_key_json_wo",
			"databricks.auth_type", "databricks.client_id_wo", "databricks.client_secret_wo",
			"databricks.personal_access_token_wo", "databricks.warehouse_id", "databricks.workspace_url",
			"dataplex.private_key_json_wo",
			"raw_config.config_json_wo", "raw_config.platform_urn_suffix",
			"redshift.database", "redshift.host_port", "redshift.password_wo", "redshift.username",
			"snowflake.account_id", "snowflake.auth_type", "snowflake.password_wo",
			"snowflake.private_key_passphrase_wo", "snowflake.private_key_wo", "snowflake.role",
			"snowflake.username", "snowflake.warehouse",
			"unity_catalog.auth_type", "unity_catalog.client_id_wo", "unity_catalog.client_secret_wo",
			"unity_catalog.personal_access_token_wo", "unity_catalog.warehouse_id", "unity_catalog.workspace_url",
		},
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_domain",
		DataSourceTypeName: "datahub_domains",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListDomainURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing domain URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:domain:") },
		OSSCompatible:  true,
		EntityType:     "domain",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_tag",
		DataSourceTypeName: "datahub_tags",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListTagURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing tag URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:tag:") },
		OSSCompatible:  true,
		EntityType:     "tag",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_glossary_node",
		DataSourceTypeName: "datahub_glossary_nodes",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListGlossaryNodeURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing glossary node URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:glossaryNode:") },
		OSSCompatible:  true,
		EntityType:     "glossaryNode",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_glossary_term",
		DataSourceTypeName: "datahub_glossary_terms",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListGlossaryTermURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing glossary term URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:glossaryTerm:") },
		OSSCompatible:  true,
		EntityType:     "glossaryTerm",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_structured_property",
		DataSourceTypeName: "datahub_structured_properties",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListStructuredPropertyURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing structured property URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:structuredProperty:") },
		OSSCompatible:  true,
		EntityType:     "structuredProperty",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_data_product",
		DataSourceTypeName: "datahub_data_products",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListDataProductURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing data product URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataProduct:") },
		OSSCompatible:  true,
		EntityType:     "dataProduct",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Data contracts (dataContract) are OSS+Cloud, enumerated via
	// searchAcrossEntities. One contract per dataset; the import ID is the bare
	// contract id (a hash of the dataset URN), with the full URN also accepted.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_data_contract",
		DataSourceTypeName: "datahub_data_contracts",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListDataContractURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing data contract URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataContract:") },
		OSSCompatible:  true,
		EntityType:     "dataContract",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Forms (form) are OSS+Cloud, enumerated via searchAcrossEntities. The
	// import ID is the bare form id, with the full URN also accepted.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_form",
		DataSourceTypeName: "datahub_forms",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListFormURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing form URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:form:") },
		OSSCompatible:  true,
		EntityType:     "form",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_ownership_type",
		DataSourceTypeName: "datahub_ownership_types",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			all, err := c.ListOwnershipTypeURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing ownership type URNs: %w", err)
			}
			// Skip the built-in ownership types that the provider cannot
			// manage. DataHub bootstraps every instance with types whose id
			// begins with "__system__" (technical_owner, business_owner,
			// data_steward, agent_owner, none -- the set grows between
			// releases, so match the prefix rather than a fixed list). The
			// datahub_ownership_type resource refuses them at plan time with
			// "Reserved type_id prefix", and terraform plan
			// -generate-config-out fails the whole run on any single resource
			// error rather than skipping it, so one built-in takes every other
			// resource in the deployment down with it.
			//
			// The filter belongs here and not in ListOwnershipTypeURNs,
			// because that client function also backs the
			// datahub_ownership_types data source, which must keep returning
			// the built-ins: users reference __system__technical_owner and
			// friends from datahub_entity_ownership, and the singular
			// datahub_ownership_type data source exists so a built-in can be
			// referenced without being taken into state. Contrast
			// datahub_ingestion_source, which filters SYSTEM sources in
			// ListIngestionSourceURNs: nothing else needs those, so the client
			// layer is the right place for that one.
			const prefix = "urn:li:ownershipType:"
			var filtered []string
			for _, urn := range all {
				if strings.HasPrefix(strings.TrimPrefix(urn, prefix), "__system__") {
					continue
				}
				filtered = append(filtered, urn)
			}
			return filtered, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:ownershipType:") },
		OSSCompatible:  true,
		EntityType:     "ownershipType",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Page modules have no list data source yet, so bulk import cannot
	// enumerate them. Registered with Enumerate: nil so the coverage test sees
	// a deliberate entry rather than an omission; import by id still works.
	importtarget.Register(importtarget.Target{
		ResourceTypeName: "datahub_page_module",
		Enumerate:        nil,
		IDFromURN:        func(urn string) string { return strings.TrimPrefix(urn, datahub.PageModuleURNPrefix) },
		OSSCompatible:    true,
		EntityType:       "dataHubPageModule",
		URNAttribute:     "urn",
		ImportIDFormat:   importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName: "datahub_page_template",
		Enumerate:        nil,
		IDFromURN:        func(urn string) string { return strings.TrimPrefix(urn, datahub.PageTemplateURNPrefix) },
		OSSCompatible:    true,
		EntityType:       "dataHubPageTemplate",
		URNAttribute:     "urn",
		ImportIDFormat:   importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_policy",
		DataSourceTypeName: "datahub_policies",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListPolicyURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing policy URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataHubPolicy:") },
		OSSCompatible:  true,
		EntityType:     "dataHubPolicy",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_corp_group",
		DataSourceTypeName: "datahub_corp_groups",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListGroupURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing group URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:corpGroup:") },
		OSSCompatible:  true,
		EntityType:     "corpGroup",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_corp_user",
		DataSourceTypeName: "datahub_corp_user",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListCorpUserURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing corp user URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:corpuser:") },
		OSSCompatible:  true,
		EntityType:     "corpuser",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Custom assertions are OSS-compatible and support enumeration for bulk
	// import. Enumerate CUSTOM-type assertions only: the `assertion` entity type
	// is shared by monitor (freshness/volume/sql) and native (dataset/field)
	// assertions, which datahub_custom_assertion does not model. The import ID is
	// the full assertion URN.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_custom_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListCustomAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing custom assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  true,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	// --- Cloud-only, no auto-enumeration (import by explicit URN) ---

	// The Cloud-only monitor assertion types share the `assertion` entity type
	// with custom, ingested (EXTERNAL), and auto (INFERRED) assertions, so each
	// enumerator filters to source==NATIVE and the sub-shape its resource models
	// (see List*AssertionURNs). EXTERNAL (e.g. dbt tests) and INFERRED (smart/AI)
	// assertions are owned by the producing system and are intentionally never
	// enumerated for import. The import ID is the full assertion URN.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_freshness_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListFreshnessAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing freshness assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  false,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_volume_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListVolumeAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing volume assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  false,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_sql_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListSQLAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing sql assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  false,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_field_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListFieldAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing field assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  false,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_schema_assertion",
		DataSourceTypeName: "datahub_assertions",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListSchemaAssertionURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing schema assertion URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return urn },
		OSSCompatible:  false,
		EntityType:     "assertion",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURN,
	})

	// Action pipelines (dataHubAction) are Cloud-only and enumerable via
	// listActionPipelines. The import ID is the bare action_id (URN suffix);
	// ImportState also accepts the full URN. The shared-instance/selective-
	// extraction caveat applies (a shared instance may hold pipelines created
	// elsewhere).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_action_pipeline",
		DataSourceTypeName: "datahub_action_pipelines",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListActionPipelineURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing action pipeline URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataHubAction:") },
		OSSCompatible:  false,
		EntityType:     "dataHubAction",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Assertion assignment rules (assertionAssignmentRule) are Cloud-only and
	// enumerable via listAssertionAssignmentRules. The import ID is the bare
	// rule_id (URN suffix); ImportState also accepts the full URN. The shared-
	// instance/selective-extraction caveat applies (a shared instance may hold
	// rules created elsewhere).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_assertion_assignment_rule",
		DataSourceTypeName: "datahub_assertion_assignment_rules",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListAssertionAssignmentRuleURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing assertion assignment rule URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:assertionAssignmentRule:") },
		OSSCompatible:  false,
		EntityType:     "assertionAssignmentRule",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// Metadata tests (the `test` entity) exist on OSS and Cloud and are
	// enumerable via listTests. The import ID is the bare test_id (URN
	// suffix); ImportState also accepts the full URN. Enumeration is the
	// natural adoption path for Cloud UI-created tests, whose ids are random
	// UUIDs.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_metadata_test",
		DataSourceTypeName: "datahub_metadata_tests",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListMetadataTestURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing metadata test URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:test:") },
		OSSCompatible:  true,
		EntityType:     "test",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// OAuth authorization servers are Cloud-only, enumerable via
	// listOAuthAuthorizationServers (OpenSearch-backed, so recently created
	// entities may lag). The import ID is the bare server_id (URN suffix);
	// ImportState also accepts the full URN. client_secret_wo is Optional (not
	// Required) WriteOnly, so this target does not extend the generate-config-out
	// ordering constraint that pins datahub_secret last.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_oauth_authorization_server",
		DataSourceTypeName: "",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListOAuthAuthorizationServerURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing OAuth authorization server URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:           func(urn string) string { return strings.TrimPrefix(urn, "urn:li:oauthAuthorizationServer:") },
		OSSCompatible:       false,
		EntityType:          "oauthAuthorizationServer",
		URNAttribute:        "urn",
		ImportIDFormat:      importtarget.ImportIDURNSuffix,
		WriteOnlyAttributes: []string{"client_secret_wo"},
	})

	// Remote executor pools are Cloud-only with no list API reachable via OSS
	// GraphQL; users supply pool IDs manually when importing.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_remote_executor_pool",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          func(urn string) string { return strings.TrimPrefix(urn, "urn:li:dataHubRemoteExecutorPool:") },
		OSSCompatible:      false,
		EntityType:         "dataHubRemoteExecutorPool",
		URNAttribute:       "urn",
		ImportIDFormat:     importtarget.ImportIDURNSuffix,
	})

	// Organization display preferences are a Cloud-only singleton. Enumeration
	// is deliberately not offered even though the URN is fixed and always
	// present: the resource owns every field it exposes, so auto-generating an
	// import for org-wide branding would nudge users into a config that blanks
	// whichever field they omit. Importing it is a deliberate choice, and the
	// import ID is ignored (see the resource's ImportState).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_organization_display_preferences",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          func(urn string) string { return urn },
		OSSCompatible:      false,
		EntityType:         "globalSettings",
		URNAttribute:       "urn",
		ImportIDFormat:     importtarget.ImportIDURN,
	})

	// --- Relationship / composite resources: no single-URN import identity ---

	// datahub_corp_group_member identifies a (group, member) pair, not a single
	// URN, so IDFromURN does not apply and there is no enumeration data source.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_corp_group_member",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          nil,
		OSSCompatible:      true,
		ImportIDFormat:     "{group_urn}|{user_urn}",
	})

	// datahub_role_assignment identifies a (role, actor) pair, so the
	// single-URN IDFromURN extraction does not apply.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_role_assignment",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          nil,
		OSSCompatible:      true,
		URNAttribute:       "actor_urn",
		ImportIDFormat:     importtarget.ImportIDURN,
	})

	// datahub_structured_property_assignment identifies an (entity, property)
	// edge, not a single URN, so IDFromURN does not apply and there is no
	// enumeration data source. OSS-compatible (upsert/removeStructuredProperties).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_structured_property_assignment",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          nil,
		OSSCompatible:      true,
		ImportIDFormat:     "{entity_urn}|{structured_property_urn}",
	})

	// datahub_entity_ownership identifies one entity's owner set, so it imports
	// by the target entity's URN rather than by a URN of its own. There is no
	// enumeration data source: the set of entities that happen to have owners
	// spans eight entity types and is not a list DataHub exposes, and it would
	// in any case be the wrong thing to enumerate -- an entity with only
	// UI-assigned owners should not be swept into Terraform management.
	// OSS-compatible (batchAddOwners/removeOwner).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_entity_ownership",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          nil,
		OSSCompatible:      true,
		URNAttribute:       "entity_urn",
		ImportIDFormat:     importtarget.ImportIDURN,
	})

	// datahub_entity_tags and datahub_entity_glossary_terms import by the
	// target entity's URN, like datahub_entity_ownership, and are not
	// enumerated for the same reason: an entity carrying only UI-assigned
	// labels should not be swept into Terraform management.
	importtarget.Register(importtarget.Target{
		ResourceTypeName: "datahub_entity_tags",
		OSSCompatible:    true,
		URNAttribute:     "entity_urn",
		ImportIDFormat:   importtarget.ImportIDURN,
	})

	importtarget.Register(importtarget.Target{
		ResourceTypeName: "datahub_entity_glossary_terms",
		OSSCompatible:    true,
		URNAttribute:     "entity_urn",
		ImportIDFormat:   importtarget.ImportIDURN,
	})

	// datahub_glossary_term_relationship identifies a (term, type, related term)
	// edge, not a single URN, so IDFromURN does not apply and there is no
	// enumeration data source. OSS-compatible (add/removeRelatedTerms).
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_glossary_term_relationship",
		DataSourceTypeName: "",
		Enumerate:          nil,
		IDFromURN:          nil,
		OSSCompatible:      true,
		ImportIDFormat:     "{term_urn}|{relationship_type}|{related_term_urn}",
	})

	// datahub_local_user_login manages native credentials for a corp user; it
	// has no list API of its own and imports by the user's URN.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:    "datahub_local_user_login",
		DataSourceTypeName:  "",
		Enumerate:           nil,
		IDFromURN:           func(urn string) string { return strings.TrimPrefix(urn, "urn:li:corpuser:") },
		OSSCompatible:       true,
		EntityType:          "corpuser",
		URNAttribute:        "user_urn",
		ImportIDFormat:      importtarget.ImportIDURNSuffix,
		WriteOnlyAttributes: []string{"initial_password"},
	})

	// Service accounts are corpUsers carrying the SERVICE_ACCOUNT subtype;
	// enumerated via listServiceAccounts. OSS-compatible on DataHub Core >= 1.4.0.
	// The import ID is the service_-prefixed username (corpuser prefix stripped);
	// ImportState re-forms the URN and the resource records the bare id.
	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_service_account",
		DataSourceTypeName: "datahub_service_accounts",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			urns, err := c.ListServiceAccountURNs(ctx)
			if err != nil {
				return nil, fmt.Errorf("listing service account URNs: %w", err)
			}
			return urns, nil
		},
		IDFromURN:      func(urn string) string { return strings.TrimPrefix(urn, "urn:li:corpuser:") },
		OSSCompatible:  true,
		EntityType:     "corpuser",
		URNAttribute:   "urn",
		ImportIDFormat: importtarget.ImportIDURNSuffix,
	})

	// --- Required+WriteOnly: must be registered LAST (see ordering note above) ---

	importtarget.Register(importtarget.Target{
		ResourceTypeName:   "datahub_secret",
		DataSourceTypeName: "datahub_secrets",
		Enumerate: func(ctx context.Context, c *datahub.Client) ([]string, error) {
			return c.ListSecretURNs(ctx)
		},
		// ImportState accepts both the full URN and the bare name; pass the full
		// URN so the provider can validate the prefix.
		IDFromURN:           func(urn string) string { return urn },
		OSSCompatible:       true,
		EntityType:          "dataHubSecret",
		URNAttribute:        "urn",
		ImportIDFormat:      importtarget.ImportIDURN,
		WriteOnlyAttributes: []string{"value"},
	})
}
