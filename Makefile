.PHONY: help build docker-build docker-push deploy test clean

# Variables
BINARY_NAME=snapshot-service
DOCKER_IMAGE=cosmos-snapshot-service
DOCKER_TAG=latest
DOCKER_REGISTRY?=your-registry

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: ## Build Go binary locally
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p bin
	go build -o bin/$(BINARY_NAME) .
	@echo "Build complete: ./bin/$(BINARY_NAME)"

test: ## Run tests
	@echo "Running tests..."
	go test -v ./...

docker-build: ## Build Docker image
	@echo "Building Docker image..."
	docker build -t $(DOCKER_IMAGE):$(DOCKER_TAG) .
	@echo "Docker image built: $(DOCKER_IMAGE):$(DOCKER_TAG)"

docker-push: docker-build ## Build and push Docker image
	@echo "Tagging image..."
	docker tag $(DOCKER_IMAGE):$(DOCKER_TAG) $(DOCKER_REGISTRY)/$(DOCKER_IMAGE):$(DOCKER_TAG)
	@echo "Pushing to registry..."
	docker push $(DOCKER_REGISTRY)/$(DOCKER_IMAGE):$(DOCKER_TAG)
	@echo "Pushed: $(DOCKER_REGISTRY)/$(DOCKER_IMAGE):$(DOCKER_TAG)"

deploy: ## Deploy to Nomad
	@echo "Deploying to Nomad..."
	nomad job run snapshot.nomad.hcl
	@echo "Deployed!"

status: ## Check Nomad job status
	@nomad job status injective-snapshot

logs: ## Tail Nomad job logs
	@echo "Fetching latest allocation..."
	@nomad job status injective-snapshot | grep -A1 "Allocations" | tail -1 | awk '{print $$1}' | xargs nomad alloc logs -f

clean: ## Clean build artifacts
	@echo "Cleaning..."
	rm -rf bin/
	@echo "Clean complete"

consul-setup: ## Setup Consul KV (edit values first!)
	@echo "Setting Consul KV keys..."
	consul kv put injective/snapshot/chain_id "injective-1"
	consul kv put injective/snapshot/binary "injectived"
	consul kv put injective/snapshot/home_dir "/home/injectived/.injectived"
	consul kv put injective/snapshot/interval "24h"
	consul kv put injective/snapshot/retention "2"
	consul kv put injective/snapshot/prune "true"
	@echo "Consul KV configured"

health-check: ## Check service health
	@curl -s http://localhost:8080/health | jq .

status-check: ## Check service status
	@curl -s http://localhost:8080/status | jq .

metrics-check: ## Check metrics
	@curl -s http://localhost:9090/metrics | grep snapshot_

.DEFAULT_GOAL := help
