// SPDX-FileCopyrightText: 2026 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/crossplane/upjet/v2/pkg/config"
	"github.com/crossplane/upjet/v2/pkg/resource/fake"
)

func TestIssue25WriteOnlyDirectSDKApply(t *testing.T) {
	var createRaw, createValue, updateRaw, updateValue string
	r := &schema.Resource{
		Schema: map[string]*schema.Schema{
			"id":      {Type: schema.TypeString, Computed: true},
			"name":    {Type: schema.TypeString, Optional: true},
			"secret":  {Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true},
			"version": {Type: schema.TypeInt, Optional: true},
		},
		CreateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
			createRaw = d.GetRawConfig().GetAttr("secret").GoString()
			createValue = d.Get("secret").(string)
			d.SetId("test")
			return nil
		},
		UpdateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
			updateRaw = d.GetRawConfig().GetAttr("secret").GoString()
			updateValue = d.Get("secret").(string)
			return nil
		},
		ReadContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
			return nil
		},
		DeleteContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
			d.SetId("")
			return nil
		},
	}
	params := map[string]any{"name": "test", "secret": "resolved-secret", "version": 1}
	rawConfig, err := schema.JSONMapToStateValue(params, r.CoreConfigSchema())
	if err != nil {
		t.Fatal(err)
	}
	n := &terraformPluginSDKExternal{
		resourceSchema: r,
		config:         &config.Resource{TerraformResource: r},
		params:         params,
		rawConfig:      rawConfig,
		logger:         logTest,
	}
	tr := &fake.Terraformed{Parameterizable: fake.Parameterizable{Parameters: params}}
	diff, err := n.getResourceDataDiff(tr, context.Background(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("create diff: %#v", diff)
	state, diags := r.Apply(context.Background(), nil, diff, nil)
	if diags.HasError() {
		t.Fatal(diags)
	}
	t.Logf("create raw=%q value=%q state=%#v", createRaw, createValue, state)
	if createRaw != `cty.StringVal("resolved-secret")` {
		t.Errorf("create raw config secret = %s", createRaw)
	}

	delete(state.Attributes, "secret")
	params["version"] = 2
	rawConfig, err = schema.JSONMapToStateValue(params, r.CoreConfigSchema())
	if err != nil {
		t.Fatal(err)
	}
	n.params = params
	n.rawConfig = rawConfig
	tr.Parameterizable.Parameters = params
	diff, err = n.getResourceDataDiff(tr, context.Background(), state, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("update diff: %#v", diff)
	_, diags = r.Apply(context.Background(), state, diff, nil)
	if diags.HasError() {
		t.Fatal(diags)
	}
	t.Logf("update raw=%q value=%q", updateRaw, updateValue)
	if updateRaw != `cty.StringVal("resolved-secret")` {
		t.Errorf("update raw config secret = %s", updateRaw)
	}
}
