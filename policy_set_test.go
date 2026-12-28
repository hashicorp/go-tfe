// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/jsonapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var inclusionTypeCases = []struct {
	name string
	val  jsonapi.NullableAttr[string]
	err  error
}{
	{"unset", nil, nil},
	{"null", NullString(), nil},
	{"global", NullableString("global"), nil},
	{"workspaces", NullableString("workspaces"), nil},
	{"stacks", NullableString("stacks"), nil},
	{"explicit", NullableString("explicit"), nil},
	{"tags", NullableString("tags"), nil},
	{"bogus", NullableString("bogus"), ErrInvalidInclusionType},
	{"empty", NullableString(""), ErrInvalidInclusionType},
}

func TestPolicySetInclusionTypeCreateValid(t *testing.T) {
	t.Parallel()
	for _, tc := range inclusionTypeCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := PolicySetCreateOptions{Name: String("my-policy-set"), InclusionType: tc.val}
			err := opts.valid()
			if tc.err == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tc.err)
			}
		})
	}
}

func TestPolicySetInclusionTypeUpdateValid(t *testing.T) {
	t.Parallel()
	for _, tc := range inclusionTypeCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := PolicySetUpdateOptions{InclusionType: tc.val}
			err := opts.valid()
			if tc.err == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tc.err)
			}
		})
	}
}

func TestPolicySetInclusionTypeEncoding(t *testing.T) {
	t.Parallel()
	attrs := func(t *testing.T, v any) map[string]any {
		t.Helper()
		body, err := serializeRequestBody(v)
		require.NoError(t, err)
		var m struct {
			Data struct{ Attributes map[string]any }
		}
		require.NoError(t, json.Unmarshal(body.(*bytes.Buffer).Bytes(), &m))
		return m.Data.Attributes
	}
	for _, kind := range []string{"create", "update"} {
		build := func(v jsonapi.NullableAttr[string]) any {
			if kind == "create" {
				return &PolicySetCreateOptions{Type: "policy-sets", Name: String("n"), InclusionType: v}
			}
			return &PolicySetUpdateOptions{Type: "policy-sets", InclusionType: v}
		}
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			a := attrs(t, build(nil))
			assert.NotContains(t, a, "inclusion-type")

			a = attrs(t, build(NullableString("tags")))
			assert.Equal(t, "tags", a["inclusion-type"])

			a = attrs(t, build(NullString()))
			assert.Contains(t, a, "inclusion-type")
			assert.Nil(t, a["inclusion-type"])
		})
	}
}

func TestPolicySetInclusionTypeDecoding(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"value":   `"inclusion-type":"global"`,
		"null":    `"inclusion-type":null`,
		"missing": `"name":"x"`,
	}
	for name, attr := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := `{"data":{"id":"polset-x","type":"policy-sets","attributes":{` + attr + `}}}`
			ps := &PolicySet{}
			require.NoError(t, jsonapi.UnmarshalPayload(strings.NewReader(doc), ps))
			if name == "value" {
				require.NotNil(t, ps.InclusionType)
				assert.Equal(t, "global", *ps.InclusionType)
			} else {
				assert.Nil(t, ps.InclusionType)
			}
		})
	}
}
