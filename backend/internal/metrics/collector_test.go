package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCollectorExposesOperationalAndDiagnosticMetrics(t *testing.T) {
	c := New()
	c.SetCacheSynced(true)
	c.SetSSEClients(3)
	c.ObserveHTTP(http.MethodGet, "/api/v1/healthz", http.StatusOK, 12*time.Millisecond)
	c.ReplaceDiagnosticIssues(map[IssueKey]int{
		{Code: "REF_GRANT_MISSING", Severity: "error", Namespace: "billing"}: 2,
	})

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}

	body := rec.Body.String()
	expectedSubstrings := []string{
		`kugada_cache_synced 1`,
		`kugada_sse_clients 3`,
		`kugada_http_requests_total{method="GET",route="/api/v1/healthz",status="200"} 1`,
		`kugada_diagnostic_issues{code="REF_GRANT_MISSING",namespace="billing",severity="error"} 2`,
	}
	for _, want := range expectedSubstrings {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics output missing %q", want)
		}
	}
}
