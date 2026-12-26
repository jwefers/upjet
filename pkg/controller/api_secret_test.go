// SPDX-FileCopyrightText: 2026 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"testing"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	fakeclient "sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestAPISecretClientGetSecretValue(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kube := fakeclient.NewClientBuilder().WithScheme(scheme).WithObjects(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "credential", Namespace: "test"},
		Data:       map[string][]byte{"present": []byte("value")},
	}).Build()
	client := &APISecretClient{kube: kube}
	selector := xpv2.SecretKeySelector{
		SecretReference: xpv2.SecretReference{Name: "credential", Namespace: "test"},
		Key:             "present",
	}
	value, err := client.GetSecretValue(context.Background(), selector)
	if err != nil {
		t.Fatal(err)
	}
	if string(value) != "value" {
		t.Fatalf("value = %q", value)
	}
	selector.Key = "missing"
	if _, err := client.GetSecretValue(context.Background(), selector); !kerrors.IsNotFound(err) {
		t.Fatalf("missing key error = %v, want NotFound", err)
	}
}
