package k8s

import (
	"context"
	"fmt"
	"sort"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// EventItem matches #/components/schemas/K8sEventItem in api/openapi.yaml.
type EventItem struct {
	Type           string `json:"type"`
	Reason         string `json:"reason"`
	Message        string `json:"message"`
	Count          int32  `json:"count"`
	FirstTimestamp string `json:"firstTimestamp,omitempty"`
	LastTimestamp  string `json:"lastTimestamp,omitempty"`
	Source         string `json:"source,omitempty"`
}

// EventsResult matches #/components/schemas/EventsResponse in api/openapi.yaml.
type EventsResult struct {
	Readable bool        `json:"readable"`
	Reason   string      `json:"reason,omitempty"`
	Items    []EventItem `json:"items"`
}

// EventClient reads Kubernetes Events for a given object UID with graceful 403 degradation.
type EventClient struct {
	typed kubernetes.Interface
}

// NewEventClient wraps a typed Kubernetes client for Event queries.
func NewEventClient(typed kubernetes.Interface) *EventClient {
	return &EventClient{typed: typed}
}

// ListForUID fetches Events matching involvedObject.uid and degrades gracefully on 403 Forbidden.
func (e *EventClient) ListForUID(ctx context.Context, namespace, uid string) (EventsResult, error) {
	if e == nil || e.typed == nil {
		return EventsResult{
			Readable: false,
			Reason:   "kubernetes events client unavailable",
			Items:    []EventItem{},
		}, nil
	}
	if uid == "" {
		return EventsResult{Readable: true, Items: []EventItem{}}, nil
	}

	evList, err := e.typed.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: "involvedObject.uid=" + uid,
	})
	if err != nil {
		if apierrors.IsForbidden(err) {
			return EventsResult{
				Readable: false,
				Reason:   "RBAC forbidden: insufficient permissions to list Events",
				Items:    []EventItem{},
			}, nil
		}
		return EventsResult{}, fmt.Errorf("list events: %w", err)
	}

	type sortableEvent struct {
		item EventItem
		ts   time.Time
	}
	sortable := make([]sortableEvent, 0, len(evList.Items))
	for i := range evList.Items {
		ev := &evList.Items[i]
		firstTS := ev.FirstTimestamp.Time
		if firstTS.IsZero() {
			firstTS = ev.CreationTimestamp.Time
		}
		lastTS := ev.LastTimestamp.Time
		if lastTS.IsZero() && !ev.EventTime.IsZero() {
			lastTS = ev.EventTime.Time
		}
		if lastTS.IsZero() {
			lastTS = firstTS
		}

		count := ev.Count
		if count == 0 && ev.Series != nil && ev.Series.Count > 0 {
			count = ev.Series.Count
		}
		if count == 0 {
			count = 1
		}

		src := ev.Source.Component
		if src == "" {
			src = ev.ReportingController
		}

		sortable = append(sortable, sortableEvent{
			ts: lastTS,
			item: EventItem{
				Type:           ev.Type,
				Reason:         ev.Reason,
				Message:        ev.Message,
				Count:          count,
				FirstTimestamp: formatTime(firstTS),
				LastTimestamp:  formatTime(lastTS),
				Source:         src,
			},
		})
	}

	// Sort newest first deterministically.
	sort.Slice(sortable, func(i, j int) bool {
		if !sortable[i].ts.Equal(sortable[j].ts) {
			return sortable[i].ts.After(sortable[j].ts)
		}
		return sortable[i].item.Reason < sortable[j].item.Reason
	})

	items := make([]EventItem, 0, len(sortable))
	for _, s := range sortable {
		items = append(items, s.item)
	}
	return EventsResult{
		Readable: true,
		Items:    items,
	}, nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
