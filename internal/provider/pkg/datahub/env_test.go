// Copyright 2026 The DataHub Project Authors
// SPDX-License-Identifier: Apache-2.0

package datahub

import "testing"

func TestTokenFromEnv(t *testing.T) {
	cases := []struct {
		name, gmsToken, token, want string
	}{
		{"primary wins", "primary", "fallback", "primary"},
		{"fallback when primary unset", "", "fallback", "fallback"},
		{"fallback when primary blank", "   ", "fallback", "fallback"},
		{"neither set", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(TokenEnvVar, tc.gmsToken)
			t.Setenv(FallbackTokenEnvVar, tc.token)
			if got := TokenFromEnv(); got != tc.want {
				t.Errorf("TokenFromEnv() = %q, want %q", got, tc.want)
			}
		})
	}
}
