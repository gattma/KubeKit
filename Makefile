REGISTRY  ?= ghcr.io/gattma
TAG       ?= latest
PROBE_TAG ?= latest

.PHONY: test build ui chart push

test:
	go test -race ./...
	go vet ./...

ui:
	cd web && npm ci && npm run build

build: ui
	go build -o bin/connection-master ./cmd/server

chart:
	helm lint charts/connection-master --set 'allowedNamespaces={team-a,team-b}'

push: build
	docker buildx build --platform linux/amd64 -t $(REGISTRY)/connection-master:$(TAG) .
	docker buildx build --platform linux/amd64 -f Dockerfile.probe -t $(REGISTRY)/connection-master-probe:$(PROBE_TAG) .
	docker buildx build --platform linux/amd64 -f Dockerfile.debug-curl -t $(REGISTRY)/connection-master-debug-curl:$(TAG) .
	docker push $(REGISTRY)/connection-master:$(TAG)
	docker push $(REGISTRY)/connection-master-probe:$(PROBE_TAG)
	docker push $(REGISTRY)/connection-master-debug-curl:$(TAG)