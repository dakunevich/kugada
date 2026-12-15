package k8s

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestEventClientListsAndSortsNewestFirst(t *testing.T) {
	t1 := metav1.NewTime(time.Now().Add(-5 * time.Minute))
	t2 := metav1.NewTime(time.Now().Add(-1 * time.Minute))

	typed := k8sfake.NewSimpleClientset(
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-old", Namespace: "app"},
			InvolvedObject: corev1.ObjectReference{UID: types.UID("uid-1")},
			Type:           "Normal",
			Reason:         "Accepted",
			Message:        "Route accepted",
			Count:          1,
			LastTimestamp:  t1,
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-new", Namespace: "app"},
			InvolvedObject: corev1.ObjectReference{UID: types.UID("uid-1")},
			Type:           "Warning",
			Reason:         "BackendNotFound",
			Message:        "Service missing",
			Count:          3,
			LastTimestamp:  t2,
		},
	)

	ec := NewEventClient(typed)
	res, err := ec.ListForUID(context.Background(), "app", "uid-1")
	if err != nil {
		t.Fatalf("ListForUID error: %v", err)
	}
	if !res.Readable || len(res.Items) != 2 {
		t.Fatalf("unexpected events result: %+v", res)
	}
	if res.Items[0].Reason != "BackendNotFound" || res.Items[1].Reason != "Accepted" {
		t.Errorf("expected newest event first, got %+v", res.Items)
	}
}

func TestEventClientDegradesGracefullyOn403(t *testing.T) {
	typed := k8sfake.NewSimpleClientset()
	typed.PrependReactor("list", "events", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "events"}, "", nil)
	})

	ec := NewEventClient(typed)
	res, err := ec.ListForUID(context.Background(), "app", "uid-1")
	if err != nil {
		t.Fatalf("expected nil error on 403 degradation, got %v", err)
	}
	if res.Readable || len(res.Items) != 0 || res.Reason == "" {
		t.Fatalf("expected readable=false with reason, got %+v", res)
	}
}
