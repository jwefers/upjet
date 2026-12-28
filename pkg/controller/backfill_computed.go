// SPDX-FileCopyrightText: 2025 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	tf "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// backfillComputedSetAttributes returns params with the computed attributes
// unset in the configuration back-filled from the given prior Terraform
// state, mirroring the proposed new state Terraform core builds before
// planning (objchange.ProposedNew).
//
// Terraform decides set membership by hashing every schema attribute of an
// element. A computed attribute the external API stamps on its own, for
// instance a per-secret last update timestamp, therefore makes the state
// element hash differently from the configured element, which never carries
// the stamp. Terraform core avoids the resulting perpetual diff by copying
// such computed values from the prior state into the configuration before
// the diff. The connector diffs the raw parameters of the managed resource
// instead, so it performs the same back-fill here, or every diff reports a
// change for such a set.
//
// Configured elements are correlated with prior elements by matching all the
// attributes that are not unset computed ones, the way objchange.ProposedNew
// correlates set elements. Parameters are returned unchanged whenever that
// correlation fails, so a real change to an element always keeps producing a
// diff.
func backfillComputedSetAttributes(params map[string]any, sm map[string]*schema.Schema, s *tf.InstanceState) map[string]any {
	if len(params) == 0 || s == nil || len(s.Attributes) == 0 {
		return params
	}
	d, err := schema.InternalMap(sm).Data(s, nil)
	if err != nil {
		return params
	}
	out, _ := backfillComputedSets(params, sm, d.Get)
	return out
}

// backfillComputedSets walks the schema, back-filling unset computed
// attributes of its set elements, and reads the prior value of an attribute
// through get, an accessor for the same schema. The second return value
// reports whether anything was back-filled.
func backfillComputedSets(params map[string]any, sm map[string]*schema.Schema, get func(string) any) (map[string]any, bool) {
	out := params
	copied := false
	for key, sc := range sm {
		cfgElems, ok := params[key].([]any)
		if !ok || len(cfgElems) == 0 {
			continue
		}
		elem, ok := sc.Elem.(*schema.Resource)
		if !ok || !hasComputedAttribute(elem.Schema) {
			continue
		}
		newElems, changed := backfillSetElements(cfgElems, priorElements(get(key)), elem.Schema)
		if !changed {
			continue
		}
		if !copied {
			out = copyMapShallow(params)
			copied = true
		}
		out[key] = newElems
	}
	return out, copied
}

// backfillSetElements returns the configured elements with the unset computed
// attributes of each copied from the prior element it correlates with. The
// second return value reports whether any element was back-filled.
func backfillSetElements(cfgElems, priorElems []any, elemSchema map[string]*schema.Schema) ([]any, bool) {
	used := make([]bool, len(priorElems))
	anyChanged := false
	newElems := make([]any, len(cfgElems))
	for i, cfgElem := range cfgElems {
		cfgMap, ok := cfgElem.(map[string]any)
		if !ok {
			newElems[i] = cfgElem
			continue
		}
		match := -1
		for j, priorElem := range priorElems {
			priorMap, ok := priorElem.(map[string]any)
			if !ok || used[j] {
				continue
			}
			if priorElementMatches(cfgMap, priorMap, elemSchema) {
				match = j
				break
			}
		}
		if match < 0 {
			newElems[i] = cfgElem
			continue
		}
		used[match] = true
		priorMap, _ := priorElems[match].(map[string]any)
		filled, filledChanged := fillComputedKeys(cfgMap, priorMap, elemSchema)
		nested, nestedChanged := backfillComputedSets(filled, elemSchema, accessorFor(priorMap))
		if filledChanged || nestedChanged {
			anyChanged = true
		}
		newElems[i] = nested
	}
	return newElems, anyChanged
}

// fillComputedKeys returns cfg with the attributes that are computed in the
// schema and unset in cfg set to the value found in prior, reporting whether
// anything was filled.
func fillComputedKeys(cfg, prior map[string]any, elemSchema map[string]*schema.Schema) (map[string]any, bool) {
	out := cfg
	filled := false
	for key, sc := range elemSchema {
		if !sc.Computed {
			continue
		}
		if v, ok := cfg[key]; ok && v != nil {
			continue
		}
		priorValue, ok := prior[key]
		if !ok {
			continue
		}
		if !filled {
			out = copyMapShallow(cfg)
			filled = true
		}
		out[key] = priorValue
	}
	return out, filled
}

// priorElementMatches reports whether a prior set element could be the state
// of a configured element: all attributes other than the ones unset in the
// configuration and computed in the schema must be equal. An unset computed
// attribute is what the back-fill is about, so it is exempt from the match.
func priorElementMatches(cfg, prior map[string]any, elemSchema map[string]*schema.Schema) bool {
	for key, sc := range elemSchema {
		cfgValue, ok := cfg[key]
		if sc.Computed && (!ok || cfgValue == nil) {
			continue
		}
		if canonValue(cfgValue) != canonValue(prior[key]) {
			return false
		}
	}
	return true
}

// hasComputedAttribute reports whether the schema, or a schema nested in one
// of its collections, contains a computed attribute. Only schemas with such
// an attribute need the back-fill.
func hasComputedAttribute(sm map[string]*schema.Schema) bool {
	for _, sc := range sm {
		if sc.Computed {
			return true
		}
		switch elem := sc.Elem.(type) {
		case *schema.Resource:
			if hasComputedAttribute(elem.Schema) {
				return true
			}
		case *schema.Schema:
			if hasComputedAttribute(map[string]*schema.Schema{"elem": elem}) {
				return true
			}
		}
	}
	return false
}

// priorElements returns the elements of a prior value read for a collection
// schema.
func priorElements(v any) []any {
	switch prior := v.(type) {
	case *schema.Set:
		return prior.List()
	case []any:
		return prior
	default:
		return nil
	}
}

// accessorFor returns an accessor reading the attributes of an object value
// found in the prior state.
func accessorFor(obj map[string]any) func(string) any {
	return func(key string) any { return obj[key] }
}

func copyMapShallow(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// canonValue renders a configuration or prior state value as a canonical
// string so the two sides, which differ in their numeric and collection
// representations, can be compared. Values of unsupported shapes fall back to
// their default formatting, which only ever suppresses a back-fill.
func canonValue(v any) string {
	if s, ok := canonScalar(v); ok {
		return s
	}
	switch value := v.(type) {
	case []any:
		parts := make([]string, len(value))
		for i, e := range value {
			parts[i] = canonValue(e)
		}
		sort.Strings(parts)
		return fmt.Sprintf("[%s]", strings.Join(parts, ","))
	case map[string]any:
		parts := make([]string, 0, len(value))
		for k, e := range value {
			parts = append(parts, fmt.Sprintf("%s=%s", k, canonValue(e)))
		}
		sort.Strings(parts)
		return fmt.Sprintf("{%s}", strings.Join(parts, ","))
	case *schema.Set:
		return canonValue(value.List())
	default:
		return fmt.Sprintf("%v", value)
	}
}

// canonScalar renders the scalar representations of a value, reporting
// whether v is a scalar.
func canonScalar(v any) (string, bool) {
	switch value := v.(type) {
	case nil:
		return "", true
	case string:
		return value, true
	case bool:
		return strconv.FormatBool(value), true
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), true
	case int:
		return strconv.Itoa(value), true
	case int64:
		return strconv.FormatInt(value, 10), true
	default:
		return "", false
	}
}
