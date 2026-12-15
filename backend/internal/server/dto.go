package server

import "time"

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

// TopologyStats matches TopologyResponse.stats in api/openapi.yaml.
type TopologyStats struct {
	TotalRoutes  int `json:"totalRoutes"`
	TotalNodes   int `json:"totalNodes"`
	TotalEdges   int `json:"totalEdges"`
	ProblemNodes int `json:"problemNodes"`
}

// TopologyResponse matches #/components/schemas/TopologyResponse in api/openapi.yaml.
type TopologyResponse struct {
	Nodes []any         `json:"nodes"`
	Edges []any         `json:"edges"`
	Stats TopologyStats `json:"stats"`
}

// ResourceDetailResponse matches #/components/schemas/ResourceDetailResponse in api/openapi.yaml.
type ResourceDetailResponse struct {
	Kind        string           `json:"kind"`
	Namespace   string           `json:"namespace,omitempty"`
	Name        string           `json:"name"`
	Status      string           `json:"status"`
	Raw         map[string]any   `json:"raw"`
	Diagnostics []any            `json:"diagnostics"`
	Relations   TopologyResponse `json:"relations"`
}
