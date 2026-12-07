// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package extracttool

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget"
)

// TargetInfo is one entry of `datahub-tf-extract targets --json`. Its field
// names are a published interface for tooling that builds import blocks
// without hard-coding the provider's import ID formats.
type TargetInfo struct {
	ResourceType        string   `json:"resource_type"`
	DataSourceType      string   `json:"data_source_type,omitempty"`
	EntityType          string   `json:"entity_type,omitempty"`
	URNAttribute        string   `json:"urn_attribute,omitempty"`
	ImportIDFormat      string   `json:"import_id_format"`
	Enumerable          bool     `json:"enumerable"`
	CloudOnly           bool     `json:"cloud_only"`
	WriteOnlyAttributes []string `json:"write_only_attributes"`
}

// Targets returns the import-target registry in registration order.
func Targets() []TargetInfo {
	all := importtarget.All()
	out := make([]TargetInfo, 0, len(all))
	for _, t := range all {
		wo := t.WriteOnlyAttributes
		if wo == nil {
			wo = []string{}
		}
		out = append(out, TargetInfo{
			ResourceType:        t.ResourceTypeName,
			DataSourceType:      t.DataSourceTypeName,
			EntityType:          t.EntityType,
			URNAttribute:        t.URNAttribute,
			ImportIDFormat:      t.ImportIDFormat,
			Enumerable:          t.Enumerate != nil,
			CloudOnly:           !t.OSSCompatible,
			WriteOnlyAttributes: wo,
		})
	}
	return out
}

// WriteTargets prints the registry to w, as indented JSON or as a table.
func WriteTargets(w io.Writer, asJSON bool) error {
	targets := Targets()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(targets); err != nil {
			return fmt.Errorf("encoding targets: %w", err)
		}
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RESOURCE TYPE\tENTITY TYPE\tIMPORT ID\tENUMERABLE\tCLOUD ONLY")
	for _, t := range targets {
		entity := t.EntityType
		if entity == "" {
			entity = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%t\n", t.ResourceType, entity, t.ImportIDFormat, t.Enumerable, t.CloudOnly)
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("writing targets: %w", err)
	}
	return nil
}
