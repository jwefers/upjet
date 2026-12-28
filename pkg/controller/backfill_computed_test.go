// SPDX-FileCopyrightText: 2025 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/crossplane/upjet/v2/pkg/config"
	"github.com/crossplane/upjet/v2/pkg/resource/fake"
	"github.com/crossplane/upjet/v2/pkg/terraform"
)

// newSetComputedResource returns a resource shaped like providers whose
// secrets-like sets nest a computed timestamp per element and whose
// CustomizeDiff marks a version attribute as computed when the set changed,
// the pattern that made such resources never converge when the external API
// restamps the timestamp on every write.
func newSetComputedResource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"id": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"secrets": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:     schema.TypeString,
							Required: true,
						},
						"value": {
							Type:      schema.TypeString,
							Required:  true,
							Sensitive: true,
						},
						"updated_at": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
			"version_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
		CustomizeDiff: customdiff.ComputedIf("version_id",
			func(_ context.Context, d *schema.ResourceDiff, _ interface{}) bool {
				return d.HasChange("secrets")
			}),
	}
}

func TestResourceDataDiffComputedInSet(t *testing.T) {
	stamped := "2026-12-27 21:44:47.481815 +0000 UTC"
	secretCfg := func(name, value string) map[string]any {
		return map[string]any{"name": name, "value": value}
	}
	secretState := func(name, value, updatedAt string) map[string]any {
		return map[string]any{"name": name, "value": value, "updated_at": updatedAt}
	}

	cases := map[string]struct {
		reason   string
		params   map[string]any
		state    map[string]any
		wantDiff bool
	}{
		"StampedComputedIsNoChange": {
			reason: "A set element whose only difference from the state element is the restamped computed timestamp must not produce a diff",
			params: map[string]any{
				"id":      "m1",
				"secrets": []any{secretCfg("MODULE_TOKEN", "secret-value")},
			},
			state: map[string]any{
				"id":         "m1",
				"secrets":    []any{secretState("MODULE_TOKEN", "secret-value", stamped)},
				"version_id": "v1",
			},
			wantDiff: false,
		},
		"StampedComputedMultiElementIsNoChange": {
			reason: "Every element of a multi-element set correlates with its state element independently",
			params: map[string]any{
				"id":      "m1",
				"secrets": []any{secretCfg("A", "va"), secretCfg("B", "vb")},
			},
			state: map[string]any{
				"id":         "m1",
				"secrets":    []any{secretState("B", "vb", stamped), secretState("A", "va", "2026-12-28 10:00:00 +0000 UTC")},
				"version_id": "v1",
			},
			wantDiff: false,
		},
		"RealElementChangeStillDiffs": {
			reason: "A changed attribute of an element breaks the correlation, so the diff must stay non-empty",
			params: map[string]any{
				"id":      "m1",
				"secrets": []any{secretCfg("MODULE_TOKEN", "rotated-value")},
			},
			state: map[string]any{
				"id":         "m1",
				"secrets":    []any{secretState("MODULE_TOKEN", "secret-value", stamped)},
				"version_id": "v1",
			},
			wantDiff: true,
		},
		"AddedElementStillDiffs": {
			reason: "A configured element without a prior counterpart must keep producing a diff",
			params: map[string]any{
				"id":      "m1",
				"secrets": []any{secretCfg("A", "va"), secretCfg("B", "vb")},
			},
			state: map[string]any{
				"id":         "m1",
				"secrets":    []any{secretState("A", "va", stamped)},
				"version_id": "v1",
			},
			wantDiff: true,
		},
		"RemovedElementStillDiffs": {
			reason: "Removing all configured elements against a populated state must keep producing a diff",
			params: map[string]any{},
			state: map[string]any{
				"id":         "m1",
				"secrets":    []any{secretState("A", "va", stamped)},
				"version_id": "v1",
			},
			wantDiff: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			res := newSetComputedResource()
			schemaBlock := res.CoreConfigSchema()
			rawConfig, err := schema.JSONMapToStateValue(tc.params, schemaBlock)
			if err != nil {
				t.Fatalf("cannot build raw config: %v", err)
			}
			stateValue, err := schema.JSONMapToStateValue(tc.state, schemaBlock)
			if err != nil {
				t.Fatalf("cannot build state value: %v", err)
			}
			s, err := res.ShimInstanceStateFromValue(stateValue)
			if err != nil {
				t.Fatalf("cannot shim instance state: %v", err)
			}
			s.ID = "m1"
			s.RawPlan = stateValue
			s.RawConfig = rawConfig

			e := &terraformPluginSDKExternal{
				ts:             terraform.Setup{},
				resourceSchema: res,
				config: &config.Resource{
					Name:              "test_module",
					TerraformResource: res,
					ExternalName:      config.IdentifierFromProvider,
				},
				params:    tc.params,
				rawConfig: rawConfig,
				logger:    logTest,
				opTracker: NewAsyncTracker(),
			}
			tr := &fake.Terraformed{
				Parameterizable: fake.Parameterizable{Parameters: tc.params},
			}

			instanceDiff, err := e.getResourceDataDiff(tr, context.Background(), s, true)
			if err != nil {
				t.Fatalf("getResourceDataDiff: %v", err)
			}
			gotDiff := instanceDiff != nil && !instanceDiff.Empty()
			if gotDiff != tc.wantDiff {
				dump := "<empty>"
				if instanceDiff != nil && !instanceDiff.Empty() {
					attrs := make([]string, 0, len(instanceDiff.Attributes))
					for k, ad := range instanceDiff.Attributes {
						attrs = append(attrs, k+" computed="+strconv.FormatBool(ad.NewComputed))
					}
					dump = strings.Join(attrs, ", ")
				}
				t.Errorf("%s: unexpected diff presence: got=%v want=%v (attributes: %s)", tc.reason, gotDiff, tc.wantDiff, dump)
			}
		})
	}
}
