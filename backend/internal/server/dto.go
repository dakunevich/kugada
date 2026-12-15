package server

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
