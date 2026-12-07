// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

// Package datahubtesting provides an in-memory mock DataHub server and
// target-agnostic scenario helpers for Terraform acceptance tests.
//
// Tests using this package point the provider at the mock server via t.Setenv:
//
//	server := datahubtesting.NewServer(t)
//	t.Setenv("DATAHUB_GMS_URL", server.URL)
//	t.Setenv("DATAHUB_GMS_TOKEN", "test-token")
//
// The same scenario functions can be re-used against a live DataHub instance
// (see the _live_test.go pattern) without modification.
package datahubtesting

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
)

// mockExecutorPool mirrors the RemoteExecutorPool GraphQL shape.
type mockExecutorPool struct {
	URN         string
	PoolID      string
	Description string
	IsDefault   bool
}

// mockIngestionSource mirrors the JSON shape that pkg/datahub sends and reads.
type mockIngestionSource struct {
	Urn                       string `json:"urn"`
	DataHubIngestionSourceKey struct {
		Value struct {
			ID string `json:"id"`
		} `json:"value"`
	} `json:"dataHubIngestionSourceKey"`
	DataHubIngestionSourceInfo struct {
		Value struct {
			Name     string `json:"name"`
			Type     string `json:"type"`
			Platform string `json:"platform,omitempty"`
			Schedule *struct {
				Interval string `json:"interval"`
				Timezone string `json:"timezone"`
			} `json:"schedule,omitempty"`
			Config struct {
				Recipe     string            `json:"recipe"`
				Version    string            `json:"version,omitempty"`
				ExecutorID string            `json:"executorId,omitempty"`
				ExtraArgs  map[string]string `json:"extraArgs,omitempty"`
				DebugMode  *bool             `json:"debugMode,omitempty"`
			} `json:"config"`
		} `json:"value"`
	} `json:"dataHubIngestionSourceInfo"`
}

type mockSecret struct {
	URN         string
	Name        string
	Description string
}

type mockServer struct {
	mu                   sync.Mutex
	ingestionSources     map[string]mockIngestionSource
	secrets              map[string]mockSecret
	pools                map[string]mockExecutorPool
	connections          map[string]mockConnection
	groups               map[string]mockGroup
	users                map[string]mockUser
	policies             map[string]mockPolicy
	domains              map[string]mockDomain
	glossaryNodes        map[string]mockGlossaryNode
	glossaryTerms        map[string]mockGlossaryTerm
	tags                 map[string]mockTag
	structuredProperties map[string]mockStructuredProperty
	// entityStructuredProps holds assigned structured-property VALUES per target
	// entity: entityURN -> propertyURN -> values. Distinct from structuredProperties
	// (which holds property DEFINITIONS).
	entityStructuredProps map[string]map[string][]spMockValue
	// globalTags holds the full globalTags list per entity URN, written via
	// the OpenAPI v3 collection endpoints (whole-aspect replace semantics).
	globalTags map[string][]string
	// entityTerms holds the glossaryTerms aspect's term URNs per entity URN.
	entityTerms map[string][]string
	// entityOwners holds the ownership aspect's owners array per target entity
	// URN. Distinct from ownershipTypes (which holds ownership type DEFINITIONS):
	// this is who owns what, under which of those types.
	entityOwners   map[string][]mockOwnerEdge
	ownershipTypes map[string]mockOwnershipType
	pageModules    map[string]mockPageModule
	pageTemplates  map[string]mockPageTemplate
	dataProducts   map[string]mockDataProduct
	assertions     map[string]mockAssertion
	// monitors holds Monitor entities keyed by monitor URN, separate from
	// assertions because the server keeps them as separate entities: deleting
	// an assertion does not delete its monitor.
	monitors        map[string]*mockMonitor
	actionPipelines map[string]mockActionPipeline
	assignmentRules map[string]mockAssignmentRule
	dataContracts   map[string]mockDataContract
	metadataTests   map[string]mockMetadataTest
	forms           map[string]mockForm
	// oauthServers holds OAuth authorization servers keyed by id;
	// oauthSecretCounter mints a fresh dataHubSecret URN per non-empty
	// clientSecret write, modelling the server's rotation orphan trail.
	oauthServers       map[string]mockOAuthServer
	oauthSecretCounter int
	// orgDisplayPreferences is the globalSettings singleton's visual section.
	// A zero value means "nothing set", which is how a fresh instance reads.
	orgDisplayPreferences mockOrgDisplayPreferences
	defaultPoolID         string
	inviteToken           string
	resetTokens           map[string]string
	ossSignUpMode         bool
	// legacyFormSchema models an instance without form publish state or owner
	// ownership-type filters. Toggled via /test-control/legacy-form-schema.
	legacyFormSchema bool
	// reformatTestDefinitions makes metadata test reads return the stored
	// definition re-marshalled (key-sorted, compact) instead of verbatim,
	// simulating a server that normalizes stored JSON. Toggled via the
	// /test-control endpoint.
	reformatTestDefinitions bool
	// failDeleteFor holds source IDs whose next DELETE should return 500.
	// Entries are consumed on first use. Used by the /test-control endpoint.
	failDeleteFor map[string]struct{}

	// unmanaged gives seeded aspect fields the server's whole-aspect replace
	// semantics; see unmanaged_aspect_fields.go.
	unmanaged unmanagedAspectFields
	// versions gives every aspect a version and enforces If-Version-Match;
	// see aspect_versions.go.
	versions aspectVersions
	// failMonitorLookup makes the getAssertionMonitor GraphQL query return an
	// error while set, simulating the transient graph/search failures the live
	// query can produce. Toggled via /test-control/fail-monitor-lookup.
	failMonitorLookup bool
	// failNextMonitorDelete makes the next DELETE on a monitor entity return
	// 500 (one-shot). Armed via /test-control/force-monitor-delete-fail.
	failNextMonitorDelete bool
	// hideMonitorLinks, hideMonitorLinkResolutions and failMonitorUpdates
	// model the graph-index lag between an assertion and its monitor; see
	// assertion_monitor_link.go.
	hideMonitorLinks           bool
	hideMonitorLinkResolutions int
	failMonitorUpdates         int
	// monitorLookups counts assertion.monitor lookups, read through
	// /test-control/monitor-lookups; see assertion_monitor_link.go.
	monitorLookups int
	// failNextAssertionTagsWrite makes the next aspect write to an assertion
	// return 500 (one-shot). Armed via /test-control/fail-next-assertion-tags-write.
	failNextAssertionTagsWrite bool
	// ossRelationshipTypes drops the Cloud-only values from the mock's
	// TermRelationshipType enum, as on open-source DataHub. Toggled via
	// /test-control/oss-relationship-types; see glossary_related_terms.go.
	ossRelationshipTypes bool
}

// NewServer starts an in-memory httptest.Server that mimics the DataHub API
// surface used by the provider. The server is closed automatically when t
// completes.
func NewServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := &mockServer{
		ingestionSources:      make(map[string]mockIngestionSource),
		secrets:               make(map[string]mockSecret),
		pools:                 make(map[string]mockExecutorPool),
		connections:           make(map[string]mockConnection),
		groups:                make(map[string]mockGroup),
		users:                 make(map[string]mockUser),
		policies:              make(map[string]mockPolicy),
		domains:               make(map[string]mockDomain),
		glossaryNodes:         make(map[string]mockGlossaryNode),
		glossaryTerms:         make(map[string]mockGlossaryTerm),
		tags:                  make(map[string]mockTag),
		structuredProperties:  make(map[string]mockStructuredProperty),
		entityStructuredProps: make(map[string]map[string][]spMockValue),
		globalTags:            make(map[string][]string),
		entityTerms:           make(map[string][]string),
		entityOwners:          make(map[string][]mockOwnerEdge),
		ownershipTypes:        make(map[string]mockOwnershipType),
		pageModules:           make(map[string]mockPageModule),
		pageTemplates:         make(map[string]mockPageTemplate),
		dataProducts:          make(map[string]mockDataProduct),
		assertions:            make(map[string]mockAssertion),
		monitors:              make(map[string]*mockMonitor),
		actionPipelines:       make(map[string]mockActionPipeline),
		assignmentRules:       make(map[string]mockAssignmentRule),
		dataContracts:         make(map[string]mockDataContract),
		metadataTests:         make(map[string]mockMetadataTest),
		forms:                 make(map[string]mockForm),
		oauthServers:          make(map[string]mockOAuthServer),
		inviteToken:           "mock-invite-token-001",
		resetTokens:           make(map[string]string),
		failDeleteFor:         make(map[string]struct{}),
	}
	s.seedUsers()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/graphql", s.handleGraphQL)
	mux.HandleFunc("/api/v2/graphql", s.handleGraphQL)
	mux.HandleFunc("/openapi/v3/entity/datahubingestionsource", s.handleIngestionSourceCollection)
	mux.HandleFunc("/openapi/v3/entity/datahubingestionsource/", s.handleIngestionSourceItem)
	mux.HandleFunc("/openapi/v3/entity/datahubsecret", s.handleSecretCollection)
	mux.HandleFunc("/openapi/v3/entity/datahubsecret/", s.handleSecretItem)
	mux.HandleFunc("/openapi/v3/entity/datahubremoteexecutorpool/", s.handleExecutorPoolItem)
	mux.HandleFunc("/openapi/v3/entity/datahubconnection/", s.handleConnectionItem)
	mux.HandleFunc("/openapi/v3/entity/datahubpagemodule/", s.handlePageModuleItem)
	mux.HandleFunc("/openapi/v3/entity/datahubpagetemplate/", s.handlePageTemplateItem)
	mux.HandleFunc("/openapi/v3/entity/corpgroup", s.handleCorpGroupCollection)
	mux.HandleFunc("/openapi/v3/entity/corpgroup/", s.handleCorpGroupItem)
	mux.HandleFunc("/openapi/v3/entity/domain", s.handleDomainWrite)
	mux.HandleFunc("/openapi/v3/entity/domain/", s.handleDomainItem)
	mux.HandleFunc("/openapi/v3/entity/glossarynode", s.handleGlossaryNodeWrite)
	mux.HandleFunc("/openapi/v3/entity/glossarynode/", s.handleGlossaryNodeItem)
	mux.HandleFunc("/openapi/v3/entity/glossaryterm", s.handleGlossaryTermWrite)
	mux.HandleFunc("/openapi/v3/entity/glossaryterm/", s.handleGlossaryTermItem)
	mux.HandleFunc("/openapi/v3/entity/structuredproperty", s.handleStructuredPropertyWrite)
	mux.HandleFunc("/openapi/v3/entity/structuredproperty/", s.handleStructuredPropertyItem)
	mux.HandleFunc("/openapi/v3/entity/tag", s.handleTagCollection)
	mux.HandleFunc("/openapi/v3/entity/tag/", s.handleTagItem)
	mux.HandleFunc("/openapi/v3/entity/globalsettings/", s.handleGlobalSettingsItem)
	mux.HandleFunc("/openapi/v3/entity/ownershiptype", s.handleOwnershipTypeCollection)
	mux.HandleFunc("/openapi/v3/entity/ownershiptype/", s.handleOwnershipTypeItem)
	mux.HandleFunc("/openapi/v3/entity/dataproduct", s.handleDataProductCollection)
	mux.HandleFunc("/openapi/v3/entity/dataproduct/", s.handleDataProductItem)
	mux.HandleFunc("/openapi/v3/entity/assertion", s.handleAssertionCollection)
	mux.HandleFunc("/openapi/v3/entity/assertion/", s.handleAssertionItem)
	mux.HandleFunc("/openapi/v3/entity/datahubaction/", s.handleActionPipelineItem)
	mux.HandleFunc("/openapi/v3/entity/datacontract/", s.handleDataContractItem)
	mux.HandleFunc("/openapi/v3/entity/test/", s.handleMetadataTestItem)
	mux.HandleFunc("/openapi/v3/entity/assertionassignmentrule/", s.handleAssignmentRuleItem)
	mux.HandleFunc("/openapi/v3/entity/form/", s.handleFormItem)
	mux.HandleFunc("/openapi/v3/entity/monitor/", s.handleMonitorEntity)
	mux.HandleFunc("/openapi/v3/entity/oauthauthorizationserver/", s.handleOAuthAuthorizationServerItem)
	mux.HandleFunc("/auth/signUp", s.handleSignUp)
	mux.HandleFunc("/openapi/v3/entity/corpuser", s.handleCorpUserCollection)
	mux.HandleFunc("/openapi/v3/entity/corpuser/", s.handleCorpUserItem)
	mux.HandleFunc("/openapi/v3/entity/datahubrole/", s.handleDataHubRoleItem)
	mux.HandleFunc("/openapi/v3/entity/datahubpolicy/", s.handleDataHubPolicyItem)
	// Test-control endpoint: POST /test-control/force-delete-fail/{sourceID}
	// registers a one-shot 500 response for the next DELETE on that source.
	mux.HandleFunc("/test-control/force-delete-fail/", s.handleForceDeleteFail)
	mux.HandleFunc("/test-control/drop-monitors", s.handleDropMonitors)
	mux.HandleFunc("/test-control/fail-monitor-lookup", s.handleFailMonitorLookup)
	mux.HandleFunc("/test-control/force-monitor-delete-fail", s.handleForceMonitorDeleteFail)
	mux.HandleFunc("/test-control/hide-monitor-links", s.handleHideMonitorLinks)
	mux.HandleFunc("/test-control/fail-monitor-updates", s.handleFailMonitorUpdates)
	mux.HandleFunc("/test-control/monitor-lookups", s.handleMonitorLookups)
	mux.HandleFunc("/test-control/fail-next-assertion-tags-write", s.handleFailNextAssertionTagsWrite)
	mux.HandleFunc("/test-control/oss-signup-mode", s.handleOSSSignUpMode)
	mux.HandleFunc("/test-control/oss-relationship-types", s.handleOSSRelationshipTypes)
	mux.HandleFunc("/test-control/reformat-test-definitions", s.handleReformatTestDefinitions)
	mux.HandleFunc("/test-control/seed-assertion", s.handleSeedAssertion)
	mux.HandleFunc("/test-control/seed-form", s.handleSeedForm)
	mux.HandleFunc("/test-control/edit-form", s.handleEditForm)
	mux.HandleFunc("/test-control/legacy-form-schema", s.handleLegacyFormSchema)
	mux.HandleFunc("/test-control/seed-owner", s.handleSeedOwner)
	mux.HandleFunc("/test-control/seed-policy", s.handleSeedPolicy)
	mux.HandleFunc("/test-control/seed-role-policy", s.handleSeedRolePolicy)
	mux.HandleFunc("/test-control/seed-unmanaged-field", s.unmanaged.handleSeedUnmanagedField)
	mux.HandleFunc("/test-control/arm-aspect-conflict", s.versions.handleArmConflict)
	mux.HandleFunc("/test-control/aspect-write-ledger", s.versions.handleLedger)
	// versions must stay outermost: it stamps systemMetadata.version on the
	// GET body every other overlay has finished shaping, and checks
	// If-Version-Match on the POST body before any handler consumes it.
	s.versions.unmanaged = &s.unmanaged
	srv := httptest.NewServer(s.versions.wrap(s.unmanaged.wrap(mux)))
	t.Cleanup(srv.Close)
	return srv
}

// handleGraphQL dispatches GraphQL operations to the appropriate mock handler.
func (s *mockServer) handleGraphQL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	body, _ := io.ReadAll(r.Body)
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, `{"errors":[{"message":"bad request"}]}`, http.StatusBadRequest)
		return
	}

	q := req.Query
	switch {
	case strings.Contains(q, "me {"):
		s.handleMe(w)
	case strings.Contains(q, "updateOrganizationDisplayPreferences"):
		s.handleUpdateOrganizationDisplayPreferences(w, req.Variables)
	case strings.Contains(q, "createSecret"):
		s.handleCreateSecret(w, req.Variables)
	case strings.Contains(q, "updateSecret"):
		s.handleUpdateSecret(w, req.Variables)
	case strings.Contains(q, "deleteSecret"):
		s.handleDeleteSecret(w, req.Variables)
	case strings.Contains(q, "listSecrets"):
		s.handleListSecrets(w, req.Variables)
	case strings.Contains(q, "listIngestionSources"):
		s.handleListIngestionSources(w)
	case strings.Contains(q, "searchAcrossEntities"):
		s.handleSearchAcrossEntities(w, req.Variables)
	case strings.Contains(q, "upsertConnection"):
		s.handleCreateOrUpdateConnection(w, req.Variables)
	case strings.Contains(q, "upsertPageModule"):
		s.handleUpsertPageModule(w, req.Variables)
	case strings.Contains(q, "deletePageModule"):
		s.handleDeletePageModule(w, req.Variables)
	case strings.Contains(q, "upsertPageTemplate"):
		s.handleUpsertPageTemplate(w, req.Variables)
	case strings.Contains(q, "deletePageTemplate"):
		s.handleDeletePageTemplate(w, req.Variables)
	case strings.Contains(q, "createDomain"):
		s.handleCreateDomain(w, req.Variables)
	case strings.Contains(q, "moveDomain"):
		s.handleMoveDomain(w, req.Variables)
	case strings.Contains(q, "deleteDomain"):
		s.handleDeleteDomain(w, req.Variables)
	case strings.Contains(q, "createGlossaryNode"):
		s.handleCreateGlossaryNode(w, req.Variables)
	case strings.Contains(q, "createGlossaryTerm"):
		s.handleCreateGlossaryTerm(w, req.Variables)
	case strings.Contains(q, "updateParentNode"):
		s.handleUpdateParentNode(w, req.Variables)
	case strings.Contains(q, "addRelatedTerms"):
		s.handleAddRelatedTerms(w, req.Variables)
	case strings.Contains(q, "removeRelatedTerms"):
		s.handleRemoveRelatedTerms(w, req.Variables)
	case strings.Contains(q, "deleteGlossaryEntity"):
		s.handleDeleteGlossaryEntity(w, req.Variables)
	case strings.Contains(q, "upsertStructuredProperties"):
		s.handleUpsertStructuredProperties(w, req.Variables)
	case strings.Contains(q, "removeStructuredProperties"):
		s.handleRemoveStructuredProperties(w, req.Variables)
	case strings.Contains(q, "deleteStructuredProperty"):
		s.handleDeleteStructuredProperty(w, req.Variables)
	case strings.Contains(q, "createTag"):
		s.handleCreateTag(w, req.Variables)
	case strings.Contains(q, "setTagColor"):
		s.handleSetTagColor(w, req.Variables)
	case strings.Contains(q, "deleteTag"):
		s.handleDeleteTag(w, req.Variables)
	case strings.Contains(q, "batchAddTags("):
		s.handleChangeLabels(w, req.Variables, "batchAddTags")
	case strings.Contains(q, "batchRemoveTags("):
		s.handleChangeLabels(w, req.Variables, "batchRemoveTags")
	case strings.Contains(q, "batchAddTerms("):
		s.handleChangeLabels(w, req.Variables, "batchAddTerms")
	case strings.Contains(q, "batchRemoveTerms("):
		s.handleChangeLabels(w, req.Variables, "batchRemoveTerms")
	case strings.Contains(q, "batchAddOwners"):
		s.handleBatchAddOwners(w, req.Variables)
	case strings.Contains(q, "removeOwner"):
		s.handleRemoveOwner(w, req.Variables)
	case strings.Contains(q, "listOwnershipTypes"):
		s.handleListOwnershipTypes(w, req.Variables)
	case strings.Contains(q, "deleteOwnershipType"):
		s.handleDeleteOwnershipType(w, req.Variables)
	case strings.Contains(q, "deleteDataProduct"):
		s.handleDeleteDataProduct(w, req.Variables)
	case strings.Contains(q, "setDomain"):
		s.handleSetDomain(w, req.Variables)
	case strings.Contains(q, "unsetDomain"):
		s.handleUnsetDomain(w, req.Variables)
	case strings.Contains(q, "updateDescription"):
		s.handleUpdateDescription(w, req.Variables)
	case strings.Contains(q, "createGroup"):
		s.handleCreateGroup(w, req.Variables)
	case strings.Contains(q, "updateName"):
		s.handleUpdateName(w, req.Variables)
	case strings.Contains(q, "updateCorpGroupProperties"):
		s.handleUpdateCorpGroupProperties(w, req.Variables)
	case strings.Contains(q, "addGroupMembers"):
		s.handleAddGroupMembers(w, req.Variables)
	case strings.Contains(q, "removeGroupMembers"):
		s.handleRemoveGroupMembers(w, req.Variables)
	case strings.Contains(q, "createNativeUserResetToken"):
		s.handleCreateNativeUserResetToken(w, req.Variables)
	case strings.Contains(q, "createInviteToken"):
		s.handleCreateInviteToken(w)
	case strings.Contains(q, "getInviteToken"):
		s.handleGetInviteToken(w)
	case strings.Contains(q, "removeUser"):
		s.handleRemoveUser(w, req.Variables)
	case strings.Contains(q, "listServiceAccounts"):
		s.handleListServiceAccounts(w)
	case strings.Contains(q, "listUsers"):
		s.handleListUsers(w)
	case strings.Contains(q, "removeGroup"):
		s.handleRemoveGroup(w, req.Variables)
	case strings.Contains(q, "listGroups"):
		s.handleListGroups(w)
	case strings.Contains(q, "batchAssignRole"):
		s.handleBatchAssignRole(w, req.Variables)
	case strings.Contains(q, "listRoles"):
		s.handleListRoles(w)
	case strings.Contains(q, "updatePolicy"):
		s.handleUpsertPolicy(w, req.Variables)
	case strings.Contains(q, "deletePolicy"):
		s.handleDeletePolicy(w, req.Variables)
	case strings.Contains(q, "listPolicies"):
		s.handleListPolicies(w)
	case strings.Contains(q, "upsertCustomAssertion"):
		s.handleUpsertCustomAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDatasetVolumeAssertionMonitor"):
		s.handleUpsertVolumeAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDatasetFreshnessAssertionMonitor"):
		s.handleUpsertFreshnessAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDatasetSqlAssertionMonitor"):
		s.handleUpsertSQLAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDatasetSchemaAssertionMonitor"):
		s.handleUpsertSchemaAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDatasetFieldAssertionMonitor"):
		s.handleUpsertFieldAssertion(w, req.Variables)
	case strings.Contains(q, "upsertDataContract"):
		s.handleUpsertDataContract(w, req.Variables)
	case strings.Contains(q, "createDynamicFormAssignment"):
		s.handleCreateDynamicFormAssignment(w, req.Variables)
	case strings.Contains(q, "createForm"):
		s.handleCreateForm(w, req.Variables)
	case strings.Contains(q, "deleteForm"):
		s.handleDeleteForm(w, req.Variables)
	case strings.Contains(q, "upsertActionPipeline"):
		s.handleUpsertActionPipeline(w, req.Variables)
	case strings.Contains(q, "stopActionPipeline"):
		s.handleStopActionPipeline(w, req.Variables)
	case strings.Contains(q, "deleteActionPipeline"):
		s.handleDeleteActionPipeline(w, req.Variables)
	case strings.Contains(q, "listActionPipelines"):
		s.handleListActionPipelines(w, req.Variables)
	case strings.Contains(q, "createTest("):
		s.handleCreateTest(w, req.Variables)
	case strings.Contains(q, "updateTest("):
		s.handleUpdateTest(w, req.Variables)
	case strings.Contains(q, "deleteTest("):
		s.handleDeleteTest(w, req.Variables)
	case strings.Contains(q, "listTests("):
		s.handleListTests(w, req.Variables)
	case strings.Contains(q, "validateTest("):
		s.handleValidateTest(w, req.Variables)
	case strings.Contains(q, "getAssertionMonitor"):
		s.handleGetAssertionMonitor(w, req.Variables)
	case strings.Contains(q, "createAssertionAssignmentRule"):
		s.handleCreateAssignmentRule(w, req.Variables)
	case strings.Contains(q, "updateAssertionAssignmentRule"):
		s.handleUpdateAssignmentRule(w, req.Variables)
	case strings.Contains(q, "deleteAssertionAssignmentRule"):
		s.handleDeleteAssignmentRule(w, req.Variables)
	case strings.Contains(q, "listAssertionAssignmentRules"):
		s.handleListAssignmentRules(w)
	case strings.Contains(q, "deleteAssertion"):
		s.handleDeleteAssertion(w, req.Variables)
	case strings.Contains(q, "upsertOAuthAuthorizationServer"):
		s.handleUpsertOAuthAuthorizationServer(w, req.Variables)
	case strings.Contains(q, "deleteOAuthAuthorizationServer"):
		s.handleDeleteOAuthAuthorizationServer(w, req.Variables)
	case strings.Contains(q, "listOAuthAuthorizationServers"):
		s.handleListOAuthAuthorizationServers(w, req.Variables)
	case strings.Contains(q, "createRemoteExecutorPool"):
		s.handleCreateExecutorPool(w, req.Variables)
	case strings.Contains(q, "updateDefaultRemoteExecutorPool"):
		s.handleUpdateDefaultExecutorPool(w, req.Variables)
	case strings.Contains(q, "updateRemoteExecutorPool"):
		s.handleUpdateExecutorPool(w, req.Variables)
	case strings.Contains(q, "getRemoteExecutorPool"):
		s.handleGetExecutorPool(w, req.Variables)
	default:
		http.Error(w, `{"errors":[{"message":"unknown operation"}]}`, http.StatusBadRequest)
	}
}

func (s *mockServer) handleMe(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{
			"me": map[string]any{
				"corpUser": map[string]any{
					"urn":      "urn:li:corpuser:testuser",
					"username": "testuser",
					"type":     "CORP_USER",
					"info": map[string]any{
						"displayName": "Test User",
						"email":       "testuser@example.com",
					},
				},
			},
		},
	})
}

func (s *mockServer) handleCreateSecret(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	name, _ := input["name"].(string)
	desc, _ := input["description"].(string)

	s.mu.Lock()
	s.secrets[name] = mockSecret{
		URN:         "urn:li:dataHubSecret:" + name,
		Name:        name,
		Description: desc,
	}
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"createSecret": "urn:li:dataHubSecret:" + name},
	})
}

func (s *mockServer) handleUpdateSecret(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	urn, _ := input["urn"].(string)
	name, _ := input["name"].(string)
	desc, _ := input["description"].(string)

	s.mu.Lock()
	s.secrets[name] = mockSecret{URN: urn, Name: name, Description: desc}
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"updateSecret": urn},
	})
}

func (s *mockServer) handleDeleteSecret(w http.ResponseWriter, variables map[string]any) {
	urn, _ := variables["urn"].(string)
	name := strings.TrimPrefix(urn, "urn:li:dataHubSecret:")

	s.mu.Lock()
	delete(s.secrets, name)
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"deleteSecret": urn},
	})
}

func (s *mockServer) handleListSecrets(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	query, _ := input["query"].(string)

	s.mu.Lock()
	defer s.mu.Unlock()

	var results []map[string]any
	for _, secret := range s.secrets {
		// "*" means match all (DataHub wildcard). Otherwise mirror DataHub's
		// substring search; the client filters for exact match afterward.
		if query == "*" || strings.Contains(secret.Name, query) {
			results = append(results, map[string]any{
				"urn":         secret.URN,
				"name":        secret.Name,
				"description": secret.Description,
			})
		}
	}
	if results == nil {
		results = []map[string]any{}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{
			"listSecrets": map[string]any{
				"total":   len(results),
				"secrets": results,
			},
		},
	})
}

func (s *mockServer) handleListIngestionSources(w http.ResponseWriter) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var results []map[string]any
	for id, src := range s.ingestionSources {
		results = append(results, map[string]any{
			"urn": "urn:li:dataHubIngestionSource:" + id,
			// The list client only reads the URN; other fields can be omitted.
			"source": map[string]any{"type": src.DataHubIngestionSourceInfo.Value.Type},
		})
	}
	if results == nil {
		results = []map[string]any{}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{
			"listIngestionSources": map[string]any{
				"total":            len(results),
				"ingestionSources": results,
			},
		},
	})
}

func (s *mockServer) handleSearchAcrossEntities(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	typesRaw, _ := input["types"].([]any)

	var entityTypes []string
	for _, t := range typesRaw {
		if ts, ok := t.(string); ok {
			entityTypes = append(entityTypes, ts)
		}
	}

	// The structured-property delete settle-barrier searches by an EXISTS
	// filter on the property's index field rather than by entity type; answer
	// it from the stored assignments.
	if field := spExistsFilterField(input); field != "" {
		s.handleSearchEntitiesWithStructuredProperty(w, field)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var results []map[string]any

	for _, et := range entityTypes {
		switch et {
		case "DATAHUB_CONNECTION":
			for connID := range s.connections {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": "urn:li:dataHubConnection:" + connID,
					},
				})
			}
		case "DOMAIN":
			for _, d := range s.domains {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": d.URN,
					},
				})
			}
		case "GLOSSARY_NODE":
			for _, n := range s.glossaryNodes {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": n.URN,
					},
				})
			}
		case "GLOSSARY_TERM":
			for _, t := range s.glossaryTerms {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": t.URN,
					},
				})
			}
		case "TAG":
			for _, t := range s.tags {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": t.URN,
					},
				})
			}
		case "STRUCTURED_PROPERTY":
			for _, sp := range s.structuredProperties {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": sp.URN,
					},
				})
			}
		case "DATA_PRODUCT":
			for _, dp := range s.dataProducts {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": dp.URN,
					},
				})
			}
		case "DATA_CONTRACT":
			for id := range s.dataContracts {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": mockDataContractURNPrefix + id,
					},
				})
			}
		case "FORM":
			for id := range s.forms {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn": mockFormURNPrefix + id,
					},
				})
			}
		case "ASSERTION":
			for _, a := range s.assertions {
				results = append(results, map[string]any{
					"entity": map[string]any{
						"urn":  a.URN,
						"info": assertionSearchInfo(a),
					},
				})
			}
		}
	}
	if results == nil {
		results = []map[string]any{}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{
			"searchAcrossEntities": map[string]any{
				"total":         len(results),
				"searchResults": results,
			},
		},
	})
}

// handleSecretItem serves GET /openapi/v3/entity/datahubsecret/{urn}.
func (s *mockServer) handleSecretItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}

	urn := strings.TrimPrefix(r.URL.Path, "/openapi/v3/entity/datahubsecret/")
	name := strings.TrimPrefix(urn, "urn:li:dataHubSecret:")

	s.mu.Lock()
	secret, ok := s.secrets[name]
	s.mu.Unlock()

	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"urn": secret.URN,
		"dataHubSecretKey": map[string]any{
			"value": map[string]any{"id": secret.Name},
		},
		"dataHubSecretValue": map[string]any{
			"value": map[string]any{
				"name":        secret.Name,
				"description": secret.Description,
			},
		},
	})
}

// handleIngestionSourceCollection handles the collection endpoint: GET lists
// (the scroll the provider's ListIngestionSourceURNs uses), POST writes.
func (s *mockServer) handleIngestionSourceCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		entities := make([]map[string]any, 0, len(s.ingestionSources))
		for _, src := range s.ingestionSources {
			entities = append(entities, map[string]any{
				"urn":                        src.Urn,
				"dataHubIngestionSourceInfo": src.DataHubIngestionSourceInfo,
			})
		}
		s.mu.Unlock()
		writeEntityListPage(w, r, "dataHubIngestionSourceInfo", entities)
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}

	body, _ := io.ReadAll(r.Body)
	var entities []mockIngestionSource
	if err := json.Unmarshal(body, &entities); err != nil || len(entities) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	entity := entities[0]
	sourceID := strings.TrimPrefix(entity.Urn, "urn:li:dataHubIngestionSource:")

	s.mu.Lock()
	s.ingestionSources[sourceID] = entity
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// handleSecretCollection serves GET /openapi/v3/entity/datahubsecret, the
// scroll the provider's ListSecretURNs uses. Like the real server it returns
// only the URN and the requested dataHubSecretValue aspect; the mock never
// held a real value, so the encrypted field carries a placeholder.
func (s *mockServer) handleSecretCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	entities := make([]map[string]any, 0, len(s.secrets))
	for _, sec := range s.secrets {
		entities = append(entities, map[string]any{
			"urn": sec.URN,
			"dataHubSecretValue": map[string]any{
				"value": map[string]any{"name": sec.Name, "value": "encrypted"},
			},
		})
	}
	s.mu.Unlock()
	writeEntityListPage(w, r, "dataHubSecretValue", entities)
}

// writeEntityListPage writes a single-page OpenAPI v3 entity list response
// (no scrollId, so the client stops after one request). An aspects parameter
// naming a different aspect than the one served yields no entities, as on the
// real server, so a client asking for the wrong aspect sees an empty list
// rather than a silently correct one.
func writeEntityListPage(w http.ResponseWriter, r *http.Request, aspect string, entities []map[string]any) {
	if a := r.URL.Query().Get("aspects"); a != "" && a != aspect {
		entities = []map[string]any{}
	}
	sort.Slice(entities, func(i, j int) bool {
		return fmt.Sprint(entities[i]["urn"]) < fmt.Sprint(entities[j]["urn"])
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"entities":   entities,
		"totalCount": len(entities),
	})
}

// poolGQL builds the GraphQL JSON shape for a mockExecutorPool.
func (s *mockServer) poolGQL(p mockExecutorPool) map[string]any {
	return map[string]any{
		"urn":            p.URN,
		"executorPoolId": p.PoolID,
		"description":    p.Description,
		"isDefault":      p.IsDefault,
		"isEmbedded":     false,
		"createdAt":      int64(0),
		"state": map[string]any{
			"status":  "READY",
			"message": "",
		},
	}
}

func (s *mockServer) handleCreateExecutorPool(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	poolID, _ := input["executorPoolId"].(string)
	desc, _ := input["description"].(string)
	isDefault, _ := input["isDefault"].(bool)

	urn := "urn:li:dataHubRemoteExecutorPool:" + poolID

	s.mu.Lock()
	s.pools[poolID] = mockExecutorPool{URN: urn, PoolID: poolID, Description: desc, IsDefault: isDefault}
	if isDefault {
		// demote previous default
		if s.defaultPoolID != "" && s.defaultPoolID != poolID {
			prev := s.pools[s.defaultPoolID]
			prev.IsDefault = false
			s.pools[s.defaultPoolID] = prev
		}
		s.defaultPoolID = poolID
	}
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"createRemoteExecutorPool": urn},
	})
}

func (s *mockServer) handleUpdateExecutorPool(w http.ResponseWriter, variables map[string]any) {
	input, _ := variables["input"].(map[string]any)
	urn, _ := input["urn"].(string)
	poolID := strings.TrimPrefix(urn, "urn:li:dataHubRemoteExecutorPool:")
	desc, _ := input["description"].(string)

	s.mu.Lock()
	if p, ok := s.pools[poolID]; ok {
		p.Description = desc
		s.pools[poolID] = p
	}
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"updateRemoteExecutorPool": true},
	})
}

func (s *mockServer) handleUpdateDefaultExecutorPool(w http.ResponseWriter, variables map[string]any) {
	urn, _ := variables["urn"].(string)
	poolID := strings.TrimPrefix(urn, "urn:li:dataHubRemoteExecutorPool:")

	s.mu.Lock()
	if s.defaultPoolID != "" && s.defaultPoolID != poolID {
		prev := s.pools[s.defaultPoolID]
		prev.IsDefault = false
		s.pools[s.defaultPoolID] = prev
	}
	if p, ok := s.pools[poolID]; ok {
		p.IsDefault = true
		s.pools[poolID] = p
	}
	s.defaultPoolID = poolID
	s.mu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"updateDefaultRemoteExecutorPool": true},
	})
}

func (s *mockServer) handleGetExecutorPool(w http.ResponseWriter, variables map[string]any) {
	urn, _ := variables["urn"].(string)
	poolID := strings.TrimPrefix(urn, "urn:li:dataHubRemoteExecutorPool:")

	s.mu.Lock()
	p, ok := s.pools[poolID]
	s.mu.Unlock()

	if !ok {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"getRemoteExecutorPool": nil},
		})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{"getRemoteExecutorPool": s.poolGQL(p)},
	})
}

// handleExecutorPoolItem handles DELETE /openapi/v3/entity/datahubremoteexecutorpool/{urn}.
func (s *mockServer) handleExecutorPoolItem(w http.ResponseWriter, r *http.Request) {
	urn := strings.TrimPrefix(r.URL.Path, "/openapi/v3/entity/datahubremoteexecutorpool/")
	poolID := strings.TrimPrefix(urn, "urn:li:dataHubRemoteExecutorPool:")

	switch r.Method {
	case http.MethodDelete:
		s.mu.Lock()
		delete(s.pools, poolID)
		if s.defaultPoolID == poolID {
			s.defaultPoolID = ""
		}
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

// handleIngestionSourceItem handles GET and DELETE on a single entity by URN.
func (s *mockServer) handleIngestionSourceItem(w http.ResponseWriter, r *http.Request) {
	// Path: /openapi/v3/entity/datahubingestionsource/{urn}
	urn := strings.TrimPrefix(r.URL.Path, "/openapi/v3/entity/datahubingestionsource/")
	sourceID := strings.TrimPrefix(urn, "urn:li:dataHubIngestionSource:")

	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		entity, ok := s.ingestionSources[sourceID]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// The stored source is a typed struct, so the ownership aspect is
		// merged in via a map round-trip rather than a struct field: the aspect
		// is written by a GraphQL mutation and never by the ingestion-source
		// resource, so it has no business in mockIngestionSource.
		body, marshalErr := json.Marshal(entity)
		aspect := s.ownershipAspect("urn:li:dataHubIngestionSource:" + sourceID)
		if marshalErr == nil && aspect != nil {
			var asMap map[string]any
			if json.Unmarshal(body, &asMap) == nil {
				asMap["ownership"] = aspect
				_ = json.NewEncoder(w).Encode(asMap)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(entity)

	case http.MethodDelete:
		s.mu.Lock()
		_, shouldFail := s.failDeleteFor[sourceID]
		if shouldFail {
			delete(s.failDeleteFor, sourceID)
			s.mu.Unlock()
			http.Error(w, "forced delete failure", http.StatusInternalServerError)
			return
		}
		delete(s.ingestionSources, sourceID)
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	default:
		http.NotFound(w, r)
	}
}

// handleForceDeleteFail registers a one-shot 500 response for the next DELETE
// on the given source. Called from test PreConfig functions via:
//
//	POST /test-control/force-delete-fail/{sourceID}
func (s *mockServer) handleForceDeleteFail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sourceID := strings.TrimPrefix(r.URL.Path, "/test-control/force-delete-fail/")
	if sourceID == "" {
		http.Error(w, "missing sourceID", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.failDeleteFor[sourceID] = struct{}{}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// handleFailMonitorLookup toggles the mock's getAssertionMonitor failure mode.
// While enabled, the query returns a GraphQL error, simulating the transient
// graph/search failures the live lookup can produce. Called from tests via:
//
//	POST /test-control/fail-monitor-lookup    (enables failures)
//	DELETE /test-control/fail-monitor-lookup  (reverts to normal)
func (s *mockServer) handleFailMonitorLookup(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	switch r.Method {
	case http.MethodPost:
		s.failMonitorLookup = true
	case http.MethodDelete:
		s.failMonitorLookup = false
	default:
		s.mu.Unlock()
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// handleDropMonitors removes every monitor from the store without touching the
// assertions. From that point getAssertionMonitor returns a nil monitor with no
// GraphQL error -- the exact shape the live server produces when the eventually
// consistent graph read misses the assertion-to-monitor edge (index lag, graph
// reindex) or when the monitor was deleted out-of-band. Tests use it to prove
// that Read treats nil-without-error as "unknown", preserving a stored
// monitor_urn, rather than as proof of absence. Called from test PreConfig via:
//
//	POST /test-control/drop-monitors
func (s *mockServer) handleDropMonitors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	s.monitors = make(map[string]*mockMonitor)
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// handleForceMonitorDeleteFail arms a one-shot 500 response for the next DELETE
// on any monitor entity. Called from test PreConfig functions via:
//
//	POST /test-control/force-monitor-delete-fail
func (s *mockServer) handleForceMonitorDeleteFail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	s.failNextMonitorDelete = true
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// handleOSSSignUpMode toggles the mock's signUp guard between OSS behavior
// (reject any pre-existing entity) and Cloud behavior (reject only if
// credentials already exist). Default is Cloud. Called from test PreConfig:
//
//	POST /test-control/oss-signup-mode   (enables OSS mode)
//	DELETE /test-control/oss-signup-mode  (reverts to Cloud mode)
func (s *mockServer) handleOSSSignUpMode(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	switch r.Method {
	case http.MethodPost:
		s.ossSignUpMode = true
	case http.MethodDelete:
		s.ossSignUpMode = false
	default:
		s.mu.Unlock()
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
