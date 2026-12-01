ROOT := $(CURDIR)
-include .env
export
ifeq ($(OS),Windows_NT)
EXE := .exe
VENV_PYTHON := Scripts/python.exe
SYSTEM_PYTHON := python
else
VENV_PYTHON := bin/python
SYSTEM_PYTHON := python3
endif
GO ?= $(if $(wildcard .runtime/tools/go/bin/go$(EXE)),$(ROOT)/.runtime/tools/go/bin/go$(EXE),go)
PYTHON ?= $(if $(wildcard .runtime/venv/$(VENV_PYTHON)),$(ROOT)/.runtime/venv/$(VENV_PYTHON),$(SYSTEM_PYTHON))
ifneq ($(wildcard .runtime/tools/docker/cli-plugins/docker-compose$(EXE)),)
export DOCKER_CONFIG := $(ROOT)/.runtime/tools/docker
endif
GOPATH ?= $(ROOT)/.runtime/gopath
export GOPATH
export CGO_ENABLED := 0
.PHONY: init-local migrate seed dev-go dev-rag test compose-config up
init-local:
	"$(PYTHON)" scripts/init_local.py $(INIT_ARGS)
migrate:
	"$(GO)" -C backend-go run -mod=readonly ./cmd/migrate
seed:
	"$(GO)" -C backend-go run -mod=readonly ./cmd/migrate -seed
dev-go: export BIND_ADDR = $(HTTP_BIND)
dev-go: export PORT = $(HTTP_PORT)
dev-go: migrate
	"$(GO)" -C backend-go run -mod=readonly ./cmd/server
dev-rag:
	cd rag-python && "$(PYTHON)" -m uvicorn app.main:app --host 127.0.0.1 --port $(RAG_PORT)
test:
	"$(GO)" -C backend-go test -mod=readonly ./...
	"$(PYTHON)" -m pytest -q rag-python/tests
compose-config:
	docker compose config -q
up: compose-config
	docker compose up --build -d
