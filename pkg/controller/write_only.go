// SPDX-FileCopyrightText: 2023 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/crossplane/upjet/v2/pkg/config"
	"github.com/crossplane/upjet/v2/pkg/schema/traverser"
)

// Elements marked WriteOnly in a Terraform schema carry values that come from
// the configuration and are never persisted into the Terraform state. The
// terraform-plugin-sdk enforces this only in its gRPC provider layer, which
// the Terraform Plugin SDK connector bypasses by calling Diff,
// RefreshWithoutUpgrade and Apply directly. The helpers here reproduce the
// enforcement where the connector handles schemas, states and diffs:
//   - isWriteOnlyKey identifies write-only elements in Terraform flatmap
//     attribute keys, and on top of the schema, the elements a provider
//     configured with config.SchemaElementOptions.SetWriteOnly, i.e. inputs
//     the external API accepts but never returns;
//   - removeWriteOnlyValues keeps write-only values out of a reconstructed
//     Terraform state.

// isWriteOnlyKey reports whether the given Terraform flatmap attribute key,
// e.g. "password_wo", "sink.0.datadog_api_key_wo" or
// "sink.3819245.datadog_api_key_wo" for a set element, addresses a schema
// element marked WriteOnly, or, if opts is not nil, an element configured
// write-only through opts. Collection index and hash segments in the key are
// consumed positionally, so keys that address collection counts or elements
// as a whole never match.
func isWriteOnlyKey(sch map[string]*schema.Schema, opts config.SchemaElementOptions, key string) bool {
	segments := strings.Split(key, ".")
	cur := sch
	path := make([]string, 0, len(segments))
	for i := 0; i < len(segments); {
		s, ok := cur[segments[i]]
		if !ok {
			return false
		}
		path = append(path, segments[i])
		i++
		if i == len(segments) {
			return s.WriteOnly || opts.WriteOnly(traverser.FieldPath(path))
		}
		switch s.Type { //nolint:exhaustive // only collections of objects can nest attributes
		case schema.TypeList, schema.TypeSet, schema.TypeMap:
		default:
			return false
		}
		el, ok := s.Elem.(*schema.Resource)
		if !ok {
			return false
		}
		// consume the index, hash or map key segment of the collection element
		i++
		cur = el.Schema
	}
	return false
}

// removeWriteOnlyValues deletes the values of the WriteOnly schema elements
// from a Terraform state JSON map, recursing into collections of objects.
// It is applied to the state reconstructed from the resource observation
// before it is turned into a Terraform instance state, so that write-only
// values never enter the Terraform state.
func removeWriteOnlyValues(m map[string]any, sch map[string]*schema.Schema) {
	if m == nil {
		return
	}
	for k, s := range sch {
		if s.WriteOnly {
			delete(m, k)
			continue
		}
		if el, ok := s.Elem.(*schema.Resource); ok {
			removeWriteOnlyValuesFromCollection(m[k], s.Type, el.Schema)
		}
	}
}

// removeWriteOnlyValuesFromCollection recurses into the object elements held
// by a Terraform list, set or map of objects.
func removeWriteOnlyValuesFromCollection(v any, t schema.ValueType, sch map[string]*schema.Schema) {
	switch t { //nolint:exhaustive // only collections of objects can nest attributes
	case schema.TypeList, schema.TypeSet:
		if items, ok := v.([]any); ok {
			for _, item := range items {
				removeWriteOnlyValuesIfInstance(item, sch)
			}
		}
	case schema.TypeMap:
		if elems, ok := v.(map[string]any); ok {
			for _, item := range elems {
				removeWriteOnlyValuesIfInstance(item, sch)
			}
		}
	}
}

// removeWriteOnlyValuesIfInstance recurses into v when it is the JSON
// representation of an object element of a collection.
func removeWriteOnlyValuesIfInstance(v any, sch map[string]*schema.Schema) {
	if im, ok := v.(map[string]any); ok {
		removeWriteOnlyValues(im, sch)
	}
}
