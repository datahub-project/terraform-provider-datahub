// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/pkg/datahub"
)

var (
	_ resource.Resource                = &entityLabelsResource{}
	_ resource.ResourceWithConfigure   = &entityLabelsResource{}
	_ resource.ResourceWithImportState = &entityLabelsResource{}
)

// entityLabelsResource backs datahub_entity_tags and datahub_entity_glossary_terms.
// Both merge a set of label URNs into one config entity's label aspect, the way
// datahub_entity_ownership merges owner pairs: state records only the labels
// the resource declared, and every removal names those labels.
type entityLabelsResource struct {
	client *datahub.Client
	kind   datahub.LabelKind
	// typeSuffix is the resource type name after "datahub_".
	typeSuffix string
	// attr is the set attribute holding the label URNs.
	attr string
	// labelRef is an expression reference to a label resource's URN, for docs.
	labelRef string
}

func NewEntityTagsResource() resource.Resource {
	return &entityLabelsResource{
		kind:       datahub.TagLabels,
		typeSuffix: "entity_tags",
		attr:       "tag_urns",
		labelRef:   "datahub_tag.<name>.urn",
	}
}

func NewEntityGlossaryTermsResource() resource.Resource {
	return &entityLabelsResource{
		kind:       datahub.GlossaryTermLabels,
		typeSuffix: "entity_glossary_terms",
		attr:       "glossary_term_urns",
		labelRef:   "datahub_glossary_term.<name>.urn",
	}
}

// labelTargetValidator rejects an entity_urn whose entity type cannot carry
// the resource's labels.
type labelTargetValidator struct {
	kind datahub.LabelKind
}

func (v labelTargetValidator) Description(_ context.Context) string {
	return "must be the URN of a supported target entity type: " + strings.Join(v.kind.SupportedEntityTypes(), ", ")
}

func (v labelTargetValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v labelTargetValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, _, err := v.kind.TargetType(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported "+v.kind.Noun+" assignment target", err.Error())
	}
}

func (r *entityLabelsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	pd := resourceProviderData(req, resp)
	if pd == nil {
		return
	}
	r.client = pd.Client
}

func (r *entityLabelsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.typeSuffix
}

func (r *entityLabelsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	noun := r.kind.Noun
	targets := "`" + strings.Join(r.kind.SupportedEntityTypes(), "`, `") + "`"
	resp.Schema = schema.Schema{
		MarkdownDescription: ossAndCloudBadge +
			fmt.Sprintf("Assigns %ss to a DataHub config entity. One resource per entity, holding a set of "+
				"%s URNs on the entity's `%s` aspect.\n\n", noun, noun, r.kind.Aspect) +
			fmt.Sprintf("## %ss added outside Terraform are preserved\n\n", strings.ToUpper(noun[:1])+noun[1:]) +
			fmt.Sprintf("This resource **merges**, like `datahub_entity_ownership`: it owns only the %ss it "+
				"declares. Create adds them, update adds newly declared %ss and removes only %ss it "+
				"previously declared, and destroy removes only %ss it declared. A %s added in the DataHub "+
				"UI survives create, update and destroy untouched. Removing a %s from the configuration "+
				"does remove it from DataHub on the next apply.\n\n", noun, noun, noun, noun, noun, noun) +
			"## Supported target entity types\n\n" +
			fmt.Sprintf("%s: the entity types `datahub_entity_ownership` accepts that also declare the `%s` "+
				"aspect. Every other type is rejected at plan time: ingested data assets because their "+
				"metadata belongs to ingestion and to business users editing the catalog, and the remaining "+
				"config entities because they have no `%s` aspect to write to.\n\n", targets, r.kind.Aspect, r.kind.Aspect) +
			r.extraDescription() +
			"## Adopting existing assignments\n\n" +
			fmt.Sprintf("Import by entity URN. Import adopts **every** %s then present on the entity, so drop "+
				"one from the configuration afterwards and the next apply removes it from DataHub.\n\n", noun) +
			"## References\n\n" +
			fmt.Sprintf("Set `entity_urn` to the target's `.urn` and each %s URN to `%s`, so Terraform creates "+
				"them first. DataHub checks that every %s exists and rejects the whole write otherwise.", noun, r.labelRef, noun),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The target entity's URN.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"entity_urn": schema.StringAttribute{
				Required: true,
				MarkdownDescription: fmt.Sprintf("URN of the entity to assign %ss to. Must be a %s URN. "+
					"Changing this forces a new resource.", noun, targets),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{labelTargetValidator{kind: r.kind}},
			},
			r.attr: schema.SetAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: fmt.Sprintf("The %s URNs this resource manages on the entity, e.g. `%s`.", noun, r.labelRef),
				Validators:          []validator.Set{urnPrefixSetValidator{prefix: r.kind.LabelPrefix}},
			},
		},
	}
}

func (r *entityLabelsResource) extraDescription() string {
	if r.kind.Aspect == datahub.TagLabels.Aspect {
		return "## Provider default tags\n\n" +
			"When the provider's `defaults.tags` is set, resources that support default tags own their " +
			"entity's complete tag list, and each apply removes tags they did not write. Do not combine " +
			"`defaults.tags` with this resource on the same entity.\n\n"
	}
	return ""
}

func (r *entityLabelsResource) getLabels(ctx context.Context, src interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}) ([]string, diag.Diagnostics) {
	var set types.Set
	diags := src.GetAttribute(ctx, path.Root(r.attr), &set)
	if diags.HasError() || set.IsNull() || set.IsUnknown() {
		return nil, diags
	}
	var labels []string
	diags.Append(set.ElementsAs(ctx, &labels, false)...)
	return labels, diags
}

func (r *entityLabelsResource) setState(ctx context.Context, state *tfsdk.State, entityURN string, labels []string) diag.Diagnostics {
	sort.Strings(labels)
	set, diags := types.SetValueFrom(ctx, types.StringType, labels)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.SetAttribute(ctx, path.Root("id"), entityURN)...)
	diags.Append(state.SetAttribute(ctx, path.Root("entity_urn"), entityURN)...)
	diags.Append(state.SetAttribute(ctx, path.Root(r.attr), set)...)
	return diags
}

func (r *entityLabelsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "The provider client was not configured. Ensure provider configuration is set.")
		return
	}
	var entityURN string
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("entity_urn"), &entityURN)...)
	desired, diags := r.getLabels(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.AddEntityLabels(ctx, r.kind, entityURN, desired); err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}

	// The mutation returns a bare Boolean, so only a read-back tells a write
	// that landed from one the server accepted and dropped.
	if len(desired) > 0 {
		actual, found, err := r.client.GetEntityLabels(ctx, r.kind, entityURN)
		if err != nil {
			resp.Diagnostics.AddError("DataHub API Error", err.Error())
			return
		}
		if !found {
			resp.Diagnostics.AddError("Target entity not found",
				fmt.Sprintf("Entity %q does not exist in DataHub after the %s assignment. Verify the entity URN.", entityURN, r.kind.Noun))
			return
		}
		if missing := labelsNotIn(desired, actual); len(missing) > 0 {
			resp.Diagnostics.AddError(fmt.Sprintf("%s assignment did not take effect", strings.ToUpper(r.kind.Noun[:1])+r.kind.Noun[1:]),
				fmt.Sprintf("After assigning %ss to %q, these were not present on read back: %s.",
					r.kind.Noun, entityURN, strings.Join(missing, ", ")))
			return
		}
	}

	resp.Diagnostics.Append(r.setState(ctx, &resp.State, entityURN, desired)...)
}

func (r *entityLabelsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "The provider client was not configured. Ensure provider configuration is set.")
		return
	}
	var entityURN string
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("entity_urn"), &entityURN)...)
	declared, diags := r.getLabels(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	actual, found, err := r.client.GetEntityLabels(ctx, r.kind, entityURN)
	if err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, entityURN, retainPresentLabels(declared, actual))...)
}

func (r *entityLabelsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "The provider client was not configured. Ensure provider configuration is set.")
		return
	}
	var entityURN string
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("entity_urn"), &entityURN)...)
	desired, diags := r.getLabels(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	prior, diags := r.getLabels(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// prior comes from state, so it holds only labels this resource declared,
	// which is what confines the removal to them.
	add, remove := labelsNotIn(desired, prior), labelsNotIn(prior, desired)
	if err := r.client.AddEntityLabels(ctx, r.kind, entityURN, add); err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}
	if err := r.client.RemoveEntityLabels(ctx, r.kind, entityURN, remove); err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, entityURN, desired)...)
}

func (r *entityLabelsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "The provider client was not configured. Ensure provider configuration is set.")
		return
	}
	var entityURN string
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("entity_urn"), &entityURN)...)
	declared, diags := r.getLabels(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The resolvers refuse a missing target entity, and a Delete that errors
	// leaves the resource in state, so check the entity still exists first.
	actual, found, err := r.client.GetEntityLabels(ctx, r.kind, entityURN)
	if err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}
	if found {
		if err := r.client.RemoveEntityLabels(ctx, r.kind, entityURN, retainPresentLabels(declared, actual)); err != nil {
			resp.Diagnostics.AddError("DataHub API Error", err.Error())
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *entityLabelsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	entityURN := strings.TrimSpace(req.ID)
	if entityURN == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected the target entity's URN.")
		return
	}
	if _, _, err := r.kind.TargetType(entityURN); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}

	actual, found, err := r.client.GetEntityLabels(ctx, r.kind, entityURN)
	if err != nil {
		resp.Diagnostics.AddError("DataHub API Error", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Entity not found", fmt.Sprintf("No entity with URN %q exists in DataHub.", entityURN))
		return
	}
	if len(actual) == 0 {
		resp.Diagnostics.AddError(fmt.Sprintf("No %ss to import", r.kind.Noun),
			fmt.Sprintf("Entity %q exists but has no %ss, so there is nothing for datahub_%s to adopt. "+
				"Assign them with terraform apply instead.", entityURN, r.kind.Noun, r.typeSuffix))
		return
	}
	resp.Diagnostics.Append(r.setState(ctx, &resp.State, entityURN, dedupeLabels(actual))...)
}

// labelsNotIn returns the distinct elements of a that are absent from b, sorted.
func labelsNotIn(a, b []string) []string {
	exclude := make(map[string]bool, len(b))
	for _, l := range b {
		exclude[l] = true
	}
	out := []string{}
	for _, l := range dedupeLabels(a) {
		if !exclude[l] {
			out = append(out, l)
		}
	}
	return out
}

// retainPresentLabels returns the declared labels that are still on the
// entity, so a label removed outside Terraform shows as drift to re-add.
func retainPresentLabels(declared, actual []string) []string {
	return labelsNotIn(declared, labelsNotIn(declared, actual))
}

func dedupeLabels(labels []string) []string {
	seen := make(map[string]bool, len(labels))
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}
