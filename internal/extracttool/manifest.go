// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package extracttool

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Manifest is written to manifest.json beside import.tf so that tooling can
// map each import block back to its DataHub URN without parsing HCL.
type Manifest struct {
	// Generator marks the file as written by this tool, so a later run only
	// ever replaces a manifest it wrote itself.
	Generator string          `json:"generator"`
	Resources []ManifestEntry `json:"resources"`
	// UnmatchedURNs lists the --urns-file entries that no enumerated resource
	// matched: absent from DataHub, of a type that cannot be enumerated, or
	// filtered out (system connections, built-in ownership types).
	UnmatchedURNs []string `json:"unmatched_urns"`
}

// ManifestEntry describes one import block.
type ManifestEntry struct {
	Address             string   `json:"address"`
	ResourceType        string   `json:"resource_type"`
	URN                 string   `json:"urn"`
	ImportID            string   `json:"import_id"`
	WriteOnlyAttributes []string `json:"write_only_attributes"`
}

func buildManifest(results []enumResult, unmatched []string) Manifest {
	m := Manifest{Generator: manifestGenerator, Resources: []ManifestEntry{}, UnmatchedURNs: unmatched}
	if m.UnmatchedURNs == nil {
		m.UnmatchedURNs = []string{}
	}
	for _, r := range results {
		wo := r.target.WriteOnlyAttributes
		if wo == nil {
			wo = []string{}
		}
		for i, urn := range r.urns {
			m.Resources = append(m.Resources, ManifestEntry{
				Address:             r.target.ResourceTypeName + "." + r.labels[i],
				ResourceType:        r.target.ResourceTypeName,
				URN:                 urn,
				ImportID:            importID(r, urn),
				WriteOnlyAttributes: wo,
			})
		}
	}
	return m
}

const manifestGenerator = "datahub-tf-extract"

// checkManifestWritable refuses to proceed when path holds a file this tool
// did not write. It runs before enumeration, so a refusal leaves the output
// directory untouched.
func checkManifestWritable(path string) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("checking for existing %s: %w", path, err)
	}
	var existing struct {
		Generator string `json:"generator"`
	}
	if json.Unmarshal(b, &existing) != nil || existing.Generator != manifestGenerator {
		return fmt.Errorf("%s exists and was not written by datahub-tf-extract; move it aside "+
			"(or use a fresh --output directory) and re-run", path)
	}
	return nil
}

func writeManifest(path string, m Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding manifest: %w", err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing manifest: %w", err)
	}
	return nil
}

// readURNsFile reads one URN per line, ignoring blank lines and lines
// starting with '#'.
func readURNsFile(path string) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	defer f.Close()

	urns := make(map[string]bool)
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		u := strings.TrimSpace(sc.Text())
		if u == "" || strings.HasPrefix(u, "#") {
			continue
		}
		if !strings.HasPrefix(u, "urn:li:") {
			return nil, fmt.Errorf("%s:%d: %q is not a DataHub URN", path, line, u)
		}
		urns[u] = true
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return urns, nil
}

// urnEntityType returns the <type> of urn:li:<type>:<key>.
func urnEntityType(urn string) string {
	rest := strings.TrimPrefix(urn, "urn:li:")
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		return rest[:i]
	}
	return ""
}
