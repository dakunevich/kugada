// Package server implements the HTTP REST API, SSE endpoint, embedded SPA handler, and Pro extension hooks.
package server

import (
	"time"

	"github.com/dakunevich/kugada/backend/internal/diagnostics"
	"github.com/dakunevich/kugada/backend/internal/topology"
)

// HealthResponse matches #/components/schemas/HealthResponse in api/openapi.yaml.
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// ReadyResponse matches #/components/schemas/ReadyResponse in api/openapi.yaml.
type ReadyResponse struct {
	Ready       bool   `json:"ready"`
	CacheSynced bool   `json:"cacheSynced"`
	Reason      string `json:"reason,omitempty"`
}

// ErrorResponse matches #/components/schemas/ErrorResponse in api/openapi.yaml.
type ErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// ResourceListItem matches #/components/schemas/ResourceListItem in api/openapi.yaml.
type ResourceListItem struct {
	Kind              string         `json:"kind"`
	Namespace         string         `json:"namespace,omitempty"`
	Name              string         `json:"name"`
	Status            string         `json:"status"`
	CreationTimestamp time.Time      `json:"creationTimestamp"`
	Summary           map[string]any `json:"summary,omitempty"`
	IssueCount        int            `json:"issueCount"`
}

// ResourceListResponse matches #/components/schemas/ResourceListResponse in api/openapi.yaml.
type ResourceListResponse struct {
	Kind  string             `json:"kind"`
	Items []ResourceListItem `json:"items"`
}

// DiagnosticsResponse matches #/components/schemas/DiagnosticsResponse in api/openapi.yaml.
type DiagnosticsResponse struct {
	Issues []diagnostics.Issue `json:"issues"`
}

// ResourceDetailResponse matches #/components/schemas/ResourceDetailResponse in api/openapi.yaml.
type ResourceDetailResponse struct {
	Kind        string              `json:"kind"`
	Namespace   string              `json:"namespace,omitempty"`
	Name        string              `json:"name"`
	Status      string              `json:"status"`
	Raw         map[string]any      `json:"raw"`
	Diagnostics []diagnostics.Issue `json:"diagnostics"`
	Relations   topology.Graph      `json:"relations"`
}
