// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package extracttool

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/datahub-project/terraform-provider-datahub/internal/provider/datahubtesting"
	"github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget"
	"github.com/datahub-project/terraform-provider-datahub/internal/provider/pkg/datahub"
)

// TestRun_URNsFileAndManifest checks that --urns-file narrows the import to
// the listed URNs, reports listed URNs that matched nothing, and that
// manifest.json describes exactly the import blocks written.
func TestRun_URNsFileAndManifest(t *testing.T) {
	srv := datahubtesting.NewServer(t)
	client, err := datahub.NewClient(srv.URL, "test-token")
	if err != nil {
		t.Fatalf("creating DataHub client: %v", err)
	}
	ctx := context.Background()
	for _, id := range []string{"pii", "finance"} {
		if _, err := client.CreateTag(ctx, datahub.CreateTagInput{ID: id, Name: id}); err != nil {
			t.Fatalf("seeding tag %q: %v", id, err)
		}
	}
	if _, err := client.CreateSecret(ctx, datahub.CreateSecretInput{Name: "MY_SECRET", Value: "v"}); err != nil {
		t.Fatalf("seeding secret: %v", err)
	}

	outDir := t.TempDir()
	urnsFile := filepath.Join(outDir, "urns.txt")
	content := "# tags to adopt\nurn:li:tag:pii\n\nurn:li:dataHubSecret:MY_SECRET\nurn:li:tag:absent\n"
	if err := os.WriteFile(urnsFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	err = Run(ctx, Options{
		GmsURL:        srv.URL,
		GmsToken:      "test-token",
		OutputDir:     outDir,
		Types:         "datahub_tag,datahub_secret",
		URNsFile:      urnsFile,
		Manifest:      true,
		SkipTerraform: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	importTF := readFile(t, filepath.Join(outDir, "import.tf"))
	if !strings.Contains(importTF, `id = "pii"`) {
		t.Errorf("import.tf is missing the listed tag:\n%s", importTF)
	}
	if strings.Contains(importTF, `id = "finance"`) {
		t.Errorf("import.tf imports a tag that was not listed:\n%s", importTF)
	}

	var m Manifest
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(outDir, "manifest.json"))), &m); err != nil {
		t.Fatalf("parsing manifest.json: %v", err)
	}
	want := []ManifestEntry{
		{Address: "datahub_tag.pii", ResourceType: "datahub_tag", URN: "urn:li:tag:pii", ImportID: "pii", WriteOnlyAttributes: []string{}},
		{
			Address: "datahub_secret.my_secret", ResourceType: "datahub_secret", URN: "urn:li:dataHubSecret:MY_SECRET",
			ImportID: "urn:li:dataHubSecret:MY_SECRET", WriteOnlyAttributes: []string{"value"},
		},
	}
	if len(m.Resources) != len(want) {
		t.Fatalf("manifest resources = %+v, want %+v", m.Resources, want)
	}
	for i := range want {
		got := m.Resources[i]
		if got.Address != want[i].Address || got.URN != want[i].URN || got.ImportID != want[i].ImportID ||
			!slices.Equal(got.WriteOnlyAttributes, want[i].WriteOnlyAttributes) {
			t.Errorf("manifest resource %d = %+v, want %+v", i, got, want[i])
		}
		if !strings.Contains(importTF, "to = "+got.Address+"\n") {
			t.Errorf("manifest address %s has no import block", got.Address)
		}
	}
	if !slices.Equal(m.UnmatchedURNs, []string{"urn:li:tag:absent"}) {
		t.Errorf("unmatched_urns = %v, want [urn:li:tag:absent]", m.UnmatchedURNs)
	}
}

func TestReadURNsFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.txt")
	if err := os.WriteFile(good, []byte("  urn:li:tag:a  \n# comment\n\nurn:li:domain:b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readURNsFile(good)
	if err != nil {
		t.Fatalf("readURNsFile: %v", err)
	}
	if len(got) != 2 || !got["urn:li:tag:a"] || !got["urn:li:domain:b"] {
		t.Errorf("readURNsFile = %v", got)
	}

	bad := filepath.Join(dir, "bad.txt")
	if err := os.WriteFile(bad, []byte("urn:li:tag:a\npii\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readURNsFile(bad); err == nil {
		t.Error("expected an error for a line that is not a URN")
	}
}

func TestWriteTargetsJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTargets(&buf, true); err != nil {
		t.Fatalf("WriteTargets: %v", err)
	}
	var got []TargetInfo
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("parsing output: %v", err)
	}
	if len(got) != len(importtarget.All()) {
		t.Fatalf("got %d targets, registry has %d", len(got), len(importtarget.All()))
	}
	byType := make(map[string]TargetInfo)
	for _, ti := range got {
		if ti.WriteOnlyAttributes == nil {
			t.Errorf("%s: write_only_attributes must be an array, not null", ti.ResourceType)
		}
		byType[ti.ResourceType] = ti
	}

	tag := byType["datahub_tag"]
	if tag.EntityType != "tag" || tag.URNAttribute != "urn" || tag.ImportIDFormat != importtarget.ImportIDURNSuffix ||
		!tag.Enumerable || tag.CloudOnly {
		t.Errorf("datahub_tag = %+v", tag)
	}
	pool := byType["datahub_remote_executor_pool"]
	if pool.Enumerable || !pool.CloudOnly {
		t.Errorf("datahub_remote_executor_pool = %+v", pool)
	}
	member := byType["datahub_corp_group_member"]
	if member.EntityType != "" || member.ImportIDFormat != "{group_urn}|{user_urn}" {
		t.Errorf("datahub_corp_group_member = %+v", member)
	}
}

func TestURNEntityType(t *testing.T) {
	cases := map[string]string{
		"urn:li:tag:pii": "tag",
		"urn:li:dataset:(urn:li:dataPlatform:hive,db.t,PROD)": "dataset",
		"urn:li:corpuser:alice@example.com":                   "corpuser",
		"not-a-urn":                                           "",
	}
	for in, want := range cases {
		if got := urnEntityType(in); got != want {
			t.Errorf("urnEntityType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRun_ManifestOnlyWithFlagAndNeverOverForeignFile(t *testing.T) {
	srv := datahubtesting.NewServer(t)
	client, err := datahub.NewClient(srv.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := client.CreateTag(ctx, datahub.CreateTagInput{ID: "pii", Name: "pii"}); err != nil {
		t.Fatal(err)
	}
	opts := Options{GmsURL: srv.URL, GmsToken: "test-token", Types: "datahub_tag", SkipTerraform: true}

	opts.OutputDir = t.TempDir()
	if err := Run(ctx, opts); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.OutputDir, "manifest.json")); !os.IsNotExist(err) {
		t.Errorf("manifest.json written without --manifest (stat err %v)", err)
	}

	opts.OutputDir = t.TempDir()
	opts.Manifest = true
	foreign := filepath.Join(opts.OutputDir, "manifest.json")
	if err := os.WriteFile(foreign, []byte(`{"name":"my-package"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, opts); err == nil {
		t.Fatal("expected Run to refuse to replace a manifest.json it did not write")
	}
	if got := readFile(t, foreign); got != `{"name":"my-package"}` {
		t.Errorf("foreign manifest.json was modified: %s", got)
	}
	if _, err := os.Stat(filepath.Join(opts.OutputDir, "import.tf")); !os.IsNotExist(err) {
		t.Error("refusal should happen before anything is written")
	}

	// A manifest from an earlier run is ours to replace.
	if err := os.WriteFile(foreign, []byte(`{"generator":"datahub-tf-extract","resources":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, opts); err != nil {
		t.Fatalf("Run over its own manifest: %v", err)
	}
}
