SHELL := /bin/sh
ROOT := $(CURDIR)
-include .env
export
GO ?= $(if $(wildcard $(ROOT)/.runtime/tools/go/bin/go),$(ROOT)/.runtime/tools/go/bin/go,go)
PYTHON ?= $(if $(wildcard $(ROOT)/.runtime/venv/bin/python),$(ROOT)/.runtime/venv/bin/python,python3)
ifneq ($(wildcard $(ROOT)/.runtime/tools/docker/cli-plugins/docker-compose),)
export DOCKER_CONFIG := $(ROOT)/.runtime/tools/docker
endif
GOPATH ?= $(ROOT)/.runtime/gopath
export GOPATH
export CGO_ENABLED := 0
.PHONY: init-local migrate seed dev-go dev-rag test compose-config up
init-local:
	python3 scripts/init_local.py $(INIT_ARGS)
migrate:
	cd backend-go && $(GO) run -mod=readonly ./cmd/migrate
seed:
	cd backend-go && $(GO) run -mod=readonly ./cmd/migrate -seed
dev-go: migrate
	cd backend-go && BIND_ADDR=$(HTTP_BIND) PORT=$(HTTP_PORT) $(GO) run -mod=readonly ./cmd/server
dev-rag:
	cd rag-python && $(PYTHON) -m uvicorn app.main:app --host 127.0.0.1 --port $(RAG_PORT)
test:
	cd backend-go && $(GO) test -mod=readonly ./...
	$(PYTHON) -m pytest -q rag-python/tests
compose-config:
	docker compose config -q
up: compose-config
	docker compose up --build -d
