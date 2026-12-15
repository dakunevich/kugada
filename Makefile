SHELL := /usr/bin/env bash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
IMAGE ?= ghcr.io/dakunevich/kugada:$(VERSION)
CLUSTER_NAME ?= kugada-dev

.PHONY: help dev gen-types build test test-backend test-frontend test-integration test-helm test-e2e lint cluster-up cluster-down fixtures-apply docker-build

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

dev: ## Run Go backend (:8080, metrics :9090) and Vite dev server (:5173) concurrently
	@trap 'kill 0' INT TERM EXIT; \
	(cd backend && go run ./cmd/server) & \
	(cd frontend && npm run dev) & \
	wait

gen-types: ## Generate TypeScript API types from api/openapi.yaml
	cd frontend && npm run gen:types

build: ## Build frontend SPA, embed into backend, and compile static Go binary to bin/kugada
	cd frontend && npm run build
	rm -rf backend/web/dist/*
	cp -R frontend/dist/* backend/web/dist/
	mkdir -p bin
	cd backend && CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=$(VERSION)" -o ../bin/kugada ./cmd/server

test: test-backend test-frontend ## Run Go (-race) and Frontend (Vitest + tsc) unit tests

test-backend: ## Run Go unit tests with race detector
	cd backend && go test -race -v ./...

test-frontend: ## Run TypeScript typecheck and Vitest component tests
	cd frontend && npm run typecheck && npm run test

test-integration: ## Run Go envtest integration tests against real local kube-apiserver + etcd
	@ASSETS=$${KUBEBUILDER_ASSETS:-$$(go run sigs.k8s.io/controller-runtime/tools/setup-envtest@release-0.20 use 1.32.x -p path)}; \
	cd backend && KUBEBUILDER_ASSETS="$$ASSETS" go test -race -tags=integration -v ./internal/k8s/...

test-helm: ## Lint Helm chart and run helm-unittest suite
	helm lint charts/kugada
	helm unittest charts/kugada

test-e2e: ## Run Playwright E2E tests
	cd e2e && npm test

lint: ## Run golangci-lint and frontend typecheck
	cd backend && golangci-lint run ./...
	cd frontend && npm run typecheck

cluster-up: ## Spin up local kind cluster with Cilium Gateway API and apply test fixtures
	CLUSTER_NAME=$(CLUSTER_NAME) ./scripts/cluster-up.sh

cluster-down: ## Delete local kind cluster
	kind delete cluster --name $(CLUSTER_NAME)

fixtures-apply: ## Apply deploy/test-fixtures/ to current kubectl context
	kubectl apply -f deploy/test-fixtures/

docker-build: ## Build production container image locally
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .
