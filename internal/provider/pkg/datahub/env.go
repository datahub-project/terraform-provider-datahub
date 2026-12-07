// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahub

import (
	"os"
	"strings"
)

// TokenEnvVar is the environment variable the provider and datahub-tf-extract
// read the GMS token from. FallbackTokenEnvVar is read only when it is unset
// or blank, so pipelines that already export the token as DATAHUB_TOKEN do not
// need a second copy of the same secret.
const (
	TokenEnvVar         = "DATAHUB_GMS_TOKEN"
	FallbackTokenEnvVar = "DATAHUB_TOKEN"
)

// TokenFromEnv returns the trimmed GMS token from the environment.
func TokenFromEnv() string {
	if t := strings.TrimSpace(os.Getenv(TokenEnvVar)); t != "" {
		return t
	}
	return strings.TrimSpace(os.Getenv(FallbackTokenEnvVar))
}
