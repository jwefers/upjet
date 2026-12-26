// SPDX-FileCopyrightText: 2023 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	tf "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"

	"github.com/crossplane/upjet/v2/pkg/config"
	"github.com/crossplane/upjet/v2/pkg/resource/fake"
)

func writeOnlyTestSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"id":   {Type: schema.TypeString, Computed: true},
		"name": {Type: schema.TypeString, Optional: true},
		"secret_wo": {
			Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true,
		},
		"domain": {Type: schema.TypeString, Optional: true},
		"sink": {
			Type: schema.TypeList, Optional: true,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"sink_type": {Type: schema.TypeString, Optional: true},
				"datadog_api_key_wo": {
					Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true,
				},
			}},
		},
		"configs": {
			Type: schema.TypeMap, Optional: true,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"token_wo": {Type: schema.TypeString, Optional: true, WriteOnly: true},
			}},
		},
	}
}

func TestIsWriteOnlyKey(t *testing.T) {
	sch := writeOnlyTestSchema()
	opts := config.SchemaElementOptions{}
	opts.SetWriteOnly("domain")
	opts.SetWriteOnly("sink.sink_type")

	cases := map[string]struct {
		sch  map[string]*schema.Schema
		opts config.SchemaElementOptions
		key  string
		want bool
	}{
		"TopLevelWriteOnly":        {sch: sch, key: "secret_wo", want: true},
		"TopLevelOrdinary":         {sch: sch, key: "name", want: false},
		"ID":                       {sch: sch, key: "id", want: false},
		"Unknown":                  {sch: sch, key: "nope", want: false},
		"NestedListWriteOnly":      {sch: sch, key: "sink.0.datadog_api_key_wo", want: true},
		"NestedSetHashedWriteOnly": {sch: sch, key: "sink.3819245678.datadog_api_key_wo", want: true},
		"NestedListOrdinary":       {sch: sch, key: "sink.0.sink_type", want: false},
		"CollectionCount":          {sch: sch, key: "sink.#", want: false},
		"ElementCount":             {sch: sch, key: "sink.0.%", want: false},
		"WholeElement":             {sch: sch, key: "sink.0", want: false},
		"MapOfResourcesWriteOnly":  {sch: sch, key: "configs.production.token_wo", want: true},
		"ScalarIsNotAContainer":    {sch: sch, key: "secret_wo.extra", want: false},
		"ConfiguredTopLevel":       {sch: sch, opts: opts, key: "domain", want: true},
		"ConfiguredNested":         {sch: sch, opts: opts, key: "sink.0.sink_type", want: true},
		"ConfiguredNeedsIndexPath": {sch: sch, opts: opts, key: "sink.sink_type", want: false},
		"UnconfiguredWithoutOpts":  {sch: sch, key: "domain", want: false},
	}
	for n, tc := range cases {
		t.Run(n, func(t *testing.T) {
			if got := isWriteOnlyKey(tc.sch, tc.opts, tc.key); got != tc.want {
				t.Errorf("isWriteOnlyKey(%q) = %t, want %t", tc.key, got, tc.want)
			}
		})
	}
}

func TestRemoveWriteOnlyValues(t *testing.T) {
	m := map[string]any{
		"name":      "n",
		"secret_wo": "s",
		"sink": []any{map[string]any{
			"sink_type":          "datadog",
			"datadog_api_key_wo": "k",
		}},
		"configs": map[string]any{
			"production": map[string]any{"token_wo": "t", "other": "o"},
		},
	}
	removeWriteOnlyValues(m, writeOnlyTestSchema())
	want := map[string]any{
		"name": "n",
		"sink": []any{map[string]any{
			"sink_type": "datadog",
		}},
		"configs": map[string]any{
			"production": map[string]any{"other": "o"},
		},
	}
	if diff := cmp.Diff(want, m); diff != "" {
		t.Errorf("removeWriteOnlyValues(...): -want, +got:\n%s", diff)
	}
}

func TestStripWriteOnlyAttributes(t *testing.T) {
	r := &schema.Resource{Schema: writeOnlyTestSchema()}
	n := &terraformPluginSDKExternal{config: &config.Resource{TerraformResource: r}}
	s := &tf.InstanceState{ID: "x", Attributes: map[string]string{
		"id":                        "x",
		"name":                      "n",
		"secret_wo":                 "s",
		"domain":                    "d",
		"sink.#":                    "1",
		"sink.0.sink_type":          "datadog",
		"sink.0.datadog_api_key_wo": "k",
	}}
	n.stripWriteOnlyAttributes(s)
	want := map[string]string{
		"id":               "x",
		"name":             "n",
		"domain":           "d",
		"sink.#":           "1",
		"sink.0.sink_type": "datadog",
	}
	if diff := cmp.Diff(want, s.Attributes); diff != "" {
		t.Errorf("stripWriteOnlyAttributes(...): -want, +got:\n%s", diff)
	}
}

func TestWriteOnlyOnlyDiffIsUpToDate(t *testing.T) {
	r := &schema.Resource{Schema: writeOnlyTestSchema()}
	cfg := &config.Resource{TerraformResource: r, SchemaElementOptions: config.SchemaElementOptions{}}
	cfg.SchemaElementOptions.SetWriteOnly("domain")
	// state as an external API read leaves it: the write-only values and the
	// never-returned domain are absent, while the ordinary values match the
	// configuration below.
	state := &tf.InstanceState{ID: "x", Attributes: map[string]string{
		"id":               "x",
		"name":             "n",
		"sink.#":           "1",
		"sink.0.sink_type": "datadog",
	}}

	cases := map[string]struct {
		params      map[string]any
		upToDate    bool
		wantWOEntry bool
	}{
		"WriteOnlyOnly": {
			params: map[string]any{"id": "x", "name": "n", "secret_wo": "s", "domain": "login.example.com",
				"sink": []any{map[string]any{"sink_type": "datadog", "datadog_api_key_wo": "k"}}},
			upToDate:    true,
			wantWOEntry: true,
		},
		"PlusOrdinaryChange": {
			params: map[string]any{"id": "x", "name": "changed", "secret_wo": "s",
				"sink": []any{map[string]any{"sink_type": "datadog", "datadog_api_key_wo": "k"}}},
			upToDate: false,
		},
		"NoChanges": {
			params:   map[string]any{"id": "x", "name": "n", "sink": []any{map[string]any{"sink_type": "datadog"}}},
			upToDate: true,
		},
	}
	for n, tc := range cases {
		t.Run(n, func(t *testing.T) {
			rawConfig, err := schema.JSONMapToStateValue(tc.params, r.CoreConfigSchema())
			if err != nil {
				t.Fatal(err)
			}
			ext := &terraformPluginSDKExternal{
				resourceSchema: r,
				config:         cfg,
				params:         tc.params,
				rawConfig:      rawConfig,
				logger:         logTest,
			}
			tr := &fake.Terraformed{Parameterizable: fake.Parameterizable{Parameters: tc.params}}
			diff, err := ext.getResourceDataDiff(tr, context.Background(), state, true)
			if err != nil {
				t.Fatal(err)
			}
			if got := ext.isUpToDateDiff(diff); got != tc.upToDate {
				t.Errorf("isUpToDateDiff(...) = %t, want %t, diff: %v", got, tc.upToDate, diff)
			}
			if tc.wantWOEntry {
				// the write-only values are kept in the diff, so that an
				// apply triggered by an ordinary change still delivers them
				for _, k := range []string{"secret_wo", "sink.0.datadog_api_key_wo"} {
					if ad, ok := diff.Attributes[k]; !ok || ad == nil {
						t.Errorf("diff does not carry the write-only entry %q: %v", k, diff)
					}
				}
			}
		})
	}
}
