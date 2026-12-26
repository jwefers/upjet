// SPDX-FileCopyrightText: 2025 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package errors

import (
	"testing"

	xperrors "github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/test"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/go-cty/cty"
	tfdiag "github.com/hashicorp/terraform-plugin-sdk/v2/diag"
)

func TestPluginSDKDiagnosticsError(t *testing.T) {
	cases := map[string]struct {
		reason string
		diags  tfdiag.Diagnostics
		want   error
	}{
		"OnlyWarnings": {
			reason: "Warnings alone must not produce an error",
			diags: tfdiag.Diagnostics{
				{Severity: tfdiag.Warning, Summary: "just a warning"},
			},
		},
		"SummaryAndDetail": {
			reason: "Detail is appended after the summary",
			diags: tfdiag.Diagnostics{
				{Severity: tfdiag.Error, Summary: "Invalid Attribute Value", Detail: `expected token_dialect to be one of ["access_token"]`},
			},
			want: xperrors.Join(
				xperrors.New("update failed"),
				xperrors.New(`Invalid Attribute Value: expected token_dialect to be one of ["access_token"]`),
			),
		},
		"AttributedError": {
			reason: "The attribute path is named last, indexes are rendered",
			diags: tfdiag.Diagnostics{
				{Severity: tfdiag.Error, Summary: "cannot use", Detail: "d", AttributePath: cty.GetAttrPath("token_encryption").IndexInt(0).GetAttr("key_name")},
			},
			want: xperrors.Join(
				xperrors.New("update failed"),
				xperrors.New("cannot use: d: token_encryption[0].key_name"),
			),
		},
		"StringIndex": {
			reason: "String index steps are rendered quoted",
			diags: tfdiag.Diagnostics{
				{Severity: tfdiag.Error, Summary: "nope", AttributePath: cty.GetAttrPath("metadata").IndexString("team")},
			},
			want: xperrors.Join(
				xperrors.New("update failed"),
				xperrors.New(`nope: metadata["team"]`),
			),
		},
		"MultipleErrorsWithWarnings": {
			reason: "All error diagnostics appear, warnings are dropped",
			diags: tfdiag.Diagnostics{
				{Severity: tfdiag.Error, Summary: "first", AttributePath: cty.GetAttrPath("a")},
				{Severity: tfdiag.Warning, Summary: "ignored"},
				{Severity: tfdiag.Error, Summary: "second"},
			},
			want: xperrors.Join(
				xperrors.New("update failed"),
				xperrors.New("first: a"),
				xperrors.New("second"),
			),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := PluginSDKDiagnosticsError("update failed", tc.diags)
			if diff := cmp.Diff(tc.want, got, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nPluginSDKDiagnosticsError(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestCTYPathString(t *testing.T) {
	cases := map[string]struct {
		path cty.Path
		want string
	}{
		"Nil":         {path: nil, want: ""},
		"Attribute":   {path: cty.GetAttrPath("token_dialect"), want: "token_dialect"},
		"NestedIndex": {path: cty.GetAttrPath("a").IndexInt(2).IndexString("k").GetAttr("b"), want: `a[2]["k"].b`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, ctyPathString(tc.path)); diff != "" {
				t.Errorf("ctyPathString(...): -want, +got:\n%s", diff)
			}
		})
	}
}
