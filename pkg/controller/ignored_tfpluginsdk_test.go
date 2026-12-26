// SPDX-FileCopyrightText: 2025 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestGetTerraformIgnoreChangesExplicitNull(t *testing.T) {
	cases := map[string]struct {
		reason       string
		forProvider  map[string]any
		initProvider map[string]any
		want         []string
	}{
		"ExplicitNullMap": {
			reason: "An explicit null in forProvider must be ignored like an absent key",
			initProvider: map[string]any{
				"map": map[string]any{"key": "bob"},
			},
			forProvider: map[string]any{"map": nil},
			want:        []string{"map"},
		},
		"ExplicitNullArray": {
			reason: "An explicit null array in forProvider must be ignored like an absent key",
			initProvider: map[string]any{
				"array": []any{"bob"},
			},
			forProvider: map[string]any{"array": nil},
			want:        []string{"array"},
		},
		"ExplicitNullArrayElement": {
			reason: "An explicit null element of a forProvider array must be ignored like an absent element",
			initProvider: map[string]any{
				"array": []any{map[string]any{"singleField": "bob"}},
			},
			forProvider: map[string]any{"array": []any{nil}},
			want:        []string{"array.0"},
		},
		"ExplicitNullInitProvider": {
			reason: "An explicit null in initProvider is not configured and must not be ignored",
			initProvider: map[string]any{
				"array": nil,
			},
			forProvider: map[string]any{"array": nil},
			want:        []string{},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := getTerraformIgnoreChanges(tc.forProvider, tc.initProvider)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("getTerraformIgnoreChanges() got = %v, want %v", got, diff)
			}
		})
	}
}
