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
	go build -o bin/kubekit ./cmd/server

chart:
	helm lint charts/kubekit --set 'allowedNamespaces={team-a,team-b}'

push: build
	docker buildx build --platform linux/amd64 -t $(REGISTRY)/kubekit:$(TAG) container
	docker buildx build --platform linux/amd64 -f container/Containerfile.probe -t $(REGISTRY)/kubekit-probe:$(PROBE_TAG) .
	docker buildx build --platform linux/amd64 -f container/Containerfile.debug-curl -t $(REGISTRY)/kubekit-debug-curl:$(TAG) .
	docker push $(REGISTRY)/kubekit:$(TAG)
	docker push $(REGISTRY)/kubekit-probe:$(PROBE_TAG)
	docker push $(REGISTRY)/kubekit-debug-curl:$(TAG)