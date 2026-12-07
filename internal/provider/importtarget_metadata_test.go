// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"context"
	"slices"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	provider "github.com/datahub-project/terraform-provider-datahub/internal/provider"
	"github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget"
)

// TestImportTargetMetadataMatchesSchema checks the registry fields that
// `datahub-tf-extract targets --json` publishes against the resource schemas.
// The CLI cannot import the provider package, so the registry carries its own
// copy of each URN attribute and write-only attribute list; this is what keeps
// those copies honest.
func TestImportTargetMetadataMatchesSchema(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	schemas := resourceSchemas(ctx, t)
	for _, tgt := range importtarget.All() {
		s, ok := schemas[tgt.ResourceTypeName]
		if !ok {
			t.Errorf("%s: registered as an import target but not a provider resource", tgt.ResourceTypeName)
			continue
		}

		if tgt.URNAttribute != "" {
			if _, ok := s.Attributes[tgt.URNAttribute]; !ok {
				t.Errorf("%s: URNAttribute %q is not a schema attribute", tgt.ResourceTypeName, tgt.URNAttribute)
			}
		}

		got := slices.Clone(tgt.WriteOnlyAttributes)
		sort.Strings(got)
		want := writeOnlyPaths("", s.Attributes, s.Blocks)
		sort.Strings(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: WriteOnlyAttributes = %v, schema has %v", tgt.ResourceTypeName, got, want)
		}

		if tgt.ImportIDFormat == "" {
			t.Errorf("%s: ImportIDFormat is empty", tgt.ResourceTypeName)
		}
		if tgt.IDFromURN == nil {
			continue
		}
		switch tgt.ImportIDFormat {
		case importtarget.ImportIDURNSuffix:
			if tgt.EntityType == "" {
				t.Errorf("%s: ImportIDFormat %q needs an EntityType", tgt.ResourceTypeName, tgt.ImportIDFormat)
				continue
			}
			urn := "urn:li:" + tgt.EntityType + ":example-id"
			if id := tgt.IDFromURN(urn); id != "example-id" {
				t.Errorf("%s: IDFromURN(%q) = %q, want the URN suffix", tgt.ResourceTypeName, urn, id)
			}
		case importtarget.ImportIDURN:
			urn := "urn:li:" + tgt.EntityType + ":example-id"
			if id := tgt.IDFromURN(urn); id != urn {
				t.Errorf("%s: IDFromURN(%q) = %q, want the full URN", tgt.ResourceTypeName, urn, id)
			}
		default:
			t.Errorf("%s: IDFromURN is set but ImportIDFormat %q is a composite", tgt.ResourceTypeName, tgt.ImportIDFormat)
		}
	}
}

func resourceSchemas(ctx context.Context, t *testing.T) map[string]schema.Schema {
	t.Helper()
	p := provider.New("test")()
	rp, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	if !ok {
		t.Fatal("provider does not implement Resources()")
	}
	out := make(map[string]schema.Schema)
	for _, factory := range rp.Resources(ctx) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "datahub"}, &meta)
		var sr resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sr)
		out[meta.TypeName] = sr.Schema
	}
	return out
}

func writeOnlyPaths(prefix string, attrs map[string]schema.Attribute, blocks map[string]schema.Block) []string {
	var out []string
	join := func(name string) string {
		if prefix == "" {
			return name
		}
		return prefix + "." + name
	}
	for name, a := range attrs {
		if a.IsWriteOnly() {
			out = append(out, join(name))
		}
		switch n := a.(type) {
		case schema.SingleNestedAttribute:
			out = append(out, writeOnlyPaths(join(name), n.Attributes, nil)...)
		case schema.ListNestedAttribute:
			out = append(out, writeOnlyPaths(join(name), n.NestedObject.Attributes, nil)...)
		case schema.SetNestedAttribute:
			out = append(out, writeOnlyPaths(join(name), n.NestedObject.Attributes, nil)...)
		case schema.MapNestedAttribute:
			out = append(out, writeOnlyPaths(join(name), n.NestedObject.Attributes, nil)...)
		}
	}
	for name, b := range blocks {
		switch n := b.(type) {
		case schema.SingleNestedBlock:
			out = append(out, writeOnlyPaths(join(name), n.Attributes, n.Blocks)...)
		case schema.ListNestedBlock:
			out = append(out, writeOnlyPaths(join(name), n.NestedObject.Attributes, n.NestedObject.Blocks)...)
		case schema.SetNestedBlock:
			out = append(out, writeOnlyPaths(join(name), n.NestedObject.Attributes, n.NestedObject.Blocks)...)
		}
	}
	return out
}
