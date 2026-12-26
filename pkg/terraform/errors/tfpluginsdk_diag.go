// SPDX-FileCopyrightText: 2025 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package errors

import (
	"fmt"
	"strings"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/hashicorp/go-cty/cty"
	tfdiag "github.com/hashicorp/terraform-plugin-sdk/v2/diag"
)

// PluginSDKDiagnosticsError returns an error representing the collected
// Terraform Plugin SDK diagnostics at SeverityError level, naming the
// attribute each diagnostic points at, when the diagnostic carries a path.
func PluginSDKDiagnosticsError(parentMessage string, diags tfdiag.Diagnostics) error {
	eds := make(tfdiag.Diagnostics, 0, len(diags))
	for _, d := range diags {
		if d.Severity == tfdiag.Error {
			eds = append(eds, d)
		}
	}
	if len(eds) == 0 {
		return nil
	}

	errs := make([]error, 0, len(eds)+1)
	errs = append(errs, errors.New(parentMessage))
	for _, d := range eds {
		errs = append(errs, errors.New(pluginSDKDiagnosticString(d)))
	}
	return errors.Join(errs...)
}

// pluginSDKDiagnosticString formats the given Plugin SDK Diagnostic
// as a string <summary>[: <detail>][: <path>].
func pluginSDKDiagnosticString(d tfdiag.Diagnostic) string {
	var msg strings.Builder
	msg.WriteString(strings.TrimSpace(d.Summary))

	if detail := strings.TrimSpace(d.Detail); detail != "" {
		msg.WriteString(": ")
		msg.WriteString(detail)
	}

	if p := ctyPathString(d.AttributePath); p != "" {
		msg.WriteString(": ")
		msg.WriteString(p)
	}

	return msg.String()
}

// ctyPathString renders a go-cty path as a dotted attribute path with
// bracketed indexes, e.g. token_encryption[0].key_name.
func ctyPathString(p cty.Path) string {
	var b strings.Builder
	for _, s := range p {
		switch st := s.(type) {
		case cty.GetAttrStep:
			if b.Len() > 0 {
				b.WriteString(".")
			}
			b.WriteString(st.Name)
		case cty.IndexStep:
			if !st.Key.IsKnown() || st.Key.IsNull() {
				b.WriteString("[*]")
				continue
			}
			switch {
			case st.Key.Type() == cty.String:
				fmt.Fprintf(&b, "[%q]", st.Key.AsString())
			case st.Key.Type() == cty.Number:
				f, _ := st.Key.AsBigFloat().Int64()
				fmt.Fprintf(&b, "[%d]", f)
			default:
				b.WriteString("[*]")
			}
		}
	}
	return b.String()
}
