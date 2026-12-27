// SPDX-FileCopyrightText: 2026 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/test"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/golang/mock/gomock"
	"github.com/google/go-cmp/cmp"
	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/upjet/v2/pkg/resource/fake/mocks"
)

// TestGetSensitiveParametersUnsetSecretSelectors covers the treatment of
// empty secret selectors during sensitive parameter resolution. Code
// generation for required secret references always renders an empty
// selector, e.g. {"name":"","key":""}, under spec.initProvider. An empty
// selector must be treated as not specified: the resolution walk skips it
// and continues to the overriding spec.forProvider reference. A populated
// selector whose Secret does not exist must still fail resolution.
func TestGetSensitiveParametersUnsetSecretSelectors(t *testing.T) {
	type args struct {
		clientFn func(client *mocks.MockSecretClient)
		from     resource.Managed
		into     map[string]any
		mapping  map[string]string
	}
	type want struct {
		out map[string]any
		err error
	}
	cases := map[string]struct {
		args
		want
	}{
		"EmptyInitProviderSelectorUsesForProvider": {
			args: args{
				clientFn: func(client *mocks.MockSecretClient) {
					client.EXPECT().GetSecretValue(gomock.Any(), gomock.Eq(xpv2.SecretKeySelector{
						SecretReference: xpv2.SecretReference{
							Name:      "rule-config-value",
							Namespace: "default",
						},
						Key: "value",
					})).Return([]byte("rule-value"), nil)
				},
				from: &fakeManaged{
					Unstructured: &unstructured.Unstructured{
						Object: map[string]any{
							"metadata": map[string]any{
								"namespace": "default",
							},
							"spec": map[string]any{
								"initProvider": map[string]any{
									"valueSecretRef": map[string]any{
										"key":  "",
										"name": "",
									},
								},
								"forProvider": map[string]any{
									"valueSecretRef": map[string]any{
										"key":  "value",
										"name": "rule-config-value",
									},
								},
							},
						},
					},
				},
				into: map[string]any{
					"some_other_key": "some_other_value",
				},
				mapping: map[string]string{
					"value": "spec.forProvider.valueSecretRef",
				},
			},
			want: want{
				out: map[string]any{
					"some_other_key": "some_other_value",
					"value":          "rule-value",
				},
			},
		},
		"EmptyInitProviderSelectorOnly": {
			args: args{
				clientFn: func(client *mocks.MockSecretClient) {},
				from: &fakeManaged{
					Unstructured: &unstructured.Unstructured{
						Object: map[string]any{
							"metadata": map[string]any{
								"namespace": "default",
							},
							"spec": map[string]any{
								"initProvider": map[string]any{
									"valueSecretRef": map[string]any{
										"key":  "",
										"name": "",
									},
								},
							},
						},
					},
				},
				into: map[string]any{
					"some_other_key": "some_other_value",
				},
				mapping: map[string]string{
					"value": "spec.forProvider.valueSecretRef",
				},
			},
			want: want{
				out: map[string]any{
					"some_other_key": "some_other_value",
				},
			},
		},
		"PopulatedSelectorWithMissingSecretFails": {
			args: args{
				clientFn: func(client *mocks.MockSecretClient) {
					client.EXPECT().GetSecretValue(gomock.Any(), gomock.Eq(xpv2.SecretKeySelector{
						SecretReference: xpv2.SecretReference{
							Name:      "missing-secret",
							Namespace: "default",
						},
						Key: "value",
					})).Return(nil, kerrors.NewNotFound(v1.Resource("secret"), "missing-secret"))
				},
				from: &fakeManaged{
					Unstructured: &unstructured.Unstructured{
						Object: map[string]any{
							"metadata": map[string]any{
								"namespace": "default",
							},
							"spec": map[string]any{
								"forProvider": map[string]any{
									"valueSecretRef": map[string]any{
										"key":  "value",
										"name": "missing-secret",
									},
								},
							},
						},
					},
				},
				into: map[string]any{
					"some_other_key": "some_other_value",
				},
				mapping: map[string]string{
					"value": "spec.forProvider.valueSecretRef",
				},
			},
			want: want{
				out: map[string]any{
					"some_other_key": "some_other_value",
				},
				err: errors.Wrapf(kerrors.NewNotFound(v1.Resource("secret"), "missing-secret"), errFmtCannotGetSecretValue, &xpv2.SecretKeySelector{
					SecretReference: xpv2.SecretReference{Name: "missing-secret", Namespace: "default"},
					Key:             "value",
				}),
			},
		},
		"EmptyInitProviderSecretReferenceUsesForProvider": {
			args: args{
				clientFn: func(client *mocks.MockSecretClient) {
					client.EXPECT().GetSecretData(gomock.Any(), gomock.Eq(&xpv2.SecretReference{
						Name:      "db-creds",
						Namespace: "default",
					})).Return(map[string][]byte{"admin": []byte("admin_pwd")}, nil)
				},
				from: &fakeManaged{
					Unstructured: &unstructured.Unstructured{
						Object: map[string]any{
							"metadata": map[string]any{
								"namespace": "default",
							},
							"spec": map[string]any{
								"initProvider": map[string]any{
									"dbPasswordsSecretRef": map[string]any{
										"name": "",
									},
								},
								"forProvider": map[string]any{
									"dbPasswordsSecretRef": map[string]any{
										"name": "db-creds",
									},
								},
							},
						},
					},
				},
				into: map[string]any{
					"some_other_key": "some_other_value",
				},
				mapping: map[string]string{
					"db_passwords": "spec.forProvider.dbPasswordsSecretRef",
				},
			},
			want: want{
				out: map[string]any{
					"some_other_key": "some_other_value",
					"db_passwords": map[string]any{
						"admin": "admin_pwd",
					},
				},
			},
		},
		"EmptySelectorInListResolvesToEmptyString": {
			args: args{
				clientFn: func(client *mocks.MockSecretClient) {
					client.EXPECT().GetSecretValue(gomock.Any(), gomock.Eq(xpv2.SecretKeySelector{
						SecretReference: xpv2.SecretReference{
							Name:      "db-passwords",
							Namespace: "default",
						},
						Key: "system",
					})).Return([]byte("system_pwd"), nil)
				},
				from: &fakeManaged{
					Unstructured: &unstructured.Unstructured{
						Object: map[string]any{
							"metadata": map[string]any{
								"namespace": "default",
							},
							"spec": map[string]any{
								"forProvider": map[string]any{
									"passwordsSecretRef": []any{
										map[string]any{"key": "", "name": ""},
										map[string]any{"key": "system", "name": "db-passwords"},
									},
								},
							},
						},
					},
				},
				into: map[string]any{
					"some_other_key": "some_other_value",
				},
				mapping: map[string]string{
					"db_passwords": "spec.forProvider.passwordsSecretRef",
				},
			},
			want: want{
				out: map[string]any{
					"some_other_key": "some_other_value",
					"db_passwords": []any{
						"",
						"system_pwd",
					},
				},
			},
		},
	}
	for name, tc := range cases {
		ctrl := gomock.NewController(t)
		m := mocks.NewMockSecretClient(ctrl)

		tc.args.clientFn(m)
		t.Run(name, func(t *testing.T) {
			gotErr := GetSensitiveParameters(context.Background(), m, tc.args.from, tc.args.into, tc.args.mapping)
			if diff := cmp.Diff(tc.want.err, gotErr, test.EquateErrors()); diff != "" {
				t.Fatalf("GetSensitiveParameters(...): -want error, +got error: %s", diff)
			}
			if diff := cmp.Diff(tc.want.out, tc.args.into); diff != "" {
				t.Errorf("GetSensitiveParameters(...) out = %v, want %v", tc.args.into, tc.want.out)
			}
		})
	}
}
