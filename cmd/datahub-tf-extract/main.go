// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

// datahub-tf-extract exports existing DataHub resources to Terraform configuration,
// allowing brownfield deployments to be adopted into Terraform state without
// manual HCL authoring.
//
// Usage:
//
//	datahub-tf-extract enumerate [flags]
//	datahub-tf-extract enumerate --output ./export
//	datahub-tf-extract enumerate --output ./export --types datahub_secret,datahub_connection
//	datahub-tf-extract enumerate --output ./export --urns-file urns.txt --manifest
//	datahub-tf-extract targets --json
//
// The enumerate command:
//  1. Enumerates all DataHub resources of each registered type.
//  2. Writes import.tf with one import block per resource (and, with
//     --manifest, manifest.json mapping each block to its URN).
//  3. Runs terraform plan -generate-config-out to generate resource blocks.
//  4. Post-processes the generated config (WriteOnly attribute stubs, platform hints).
//  5. Writes variables.tf for any sensitive values and IMPORT_README.md.
//  6. Run terraform apply on the output directory to import the resources into state.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/datahub-project/terraform-provider-datahub/internal/extracttool"

	// Side-effect import: registers every import target. This is the same
	// framework-free package the provider imports, so the CLI enumerates exactly
	// the set of types the provider can import - no separately-maintained list.
	_ "github.com/datahub-project/terraform-provider-datahub/internal/provider/importtarget/targets"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "enumerate":
		runEnumerate(os.Args[2:])
	case "targets":
		runTargets(os.Args[2:])
	case "version", "--version", "-version":
		fmt.Printf("datahub-tf-extract %s\n", version)
	case "help", "--help", "-help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func runEnumerate(args []string) {
	fs := flag.NewFlagSet("enumerate", flag.ExitOnError)
	output := fs.String("output", ".", "Directory to write generated files into")
	types := fs.String("types", "", "Comma-separated resource types to include (default: all)")
	skipTF := fs.Bool("skip-terraform", false, "Write import.tf only; skip terraform init/plan steps")
	skipVal := fs.Bool("skip-validation", false, "Skip final terraform plan validation")
	urnsFile := fs.String("urns-file", "", "File of URNs (one per line) to restrict the import to")
	manifest := fs.Bool("manifest", false, "Also write manifest.json mapping each import block to its URN")
	_ = fs.Parse(args)

	opts := extracttool.Options{
		OutputDir:       *output,
		Types:           *types,
		ProviderVersion: version,
		SkipTerraform:   *skipTF,
		SkipValidation:  *skipVal,
		URNsFile:        *urnsFile,
		Manifest:        *manifest,
	}

	if err := extracttool.Run(context.Background(), opts); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runTargets(args []string) {
	fs := flag.NewFlagSet("targets", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "Print the registry as JSON")
	_ = fs.Parse(args)

	if err := extracttool.WriteTargets(os.Stdout, *asJSON); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `datahub-tf-extract -- extracts DataHub resources to Terraform configuration

Reads DATAHUB_GMS_URL and DATAHUB_GMS_TOKEN (or DATAHUB_TOKEN) from the environment.

Commands:
  enumerate   Enumerate DataHub resources and generate Terraform configuration
  targets     List the resource types that can be imported, and their import ID formats

enumerate flags:
  --output string         Output directory (default ".")
  --types string          Comma-separated types to include (default: all)
  --skip-terraform        Write import.tf only; skip terraform init/plan
  --skip-validation       Skip final terraform plan validation
  --urns-file string      File of URNs (one per line, # comments) to restrict the import to
  --manifest              Also write manifest.json (address, URN, import ID, write-only
                          attributes of each import block)

targets flags:
  --json                  Print as JSON (resource_type, entity_type, urn_attribute,
                          import_id_format, enumerable, cloud_only, write_only_attributes)

Example:
  datahub-tf-extract enumerate --output ./export
  datahub-tf-extract enumerate --output ./export --types datahub_secret,datahub_connection
  datahub-tf-extract enumerate --output ./export --urns-file urns.txt --manifest
  datahub-tf-extract targets --json
`)
}
