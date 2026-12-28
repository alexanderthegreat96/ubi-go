# Makefile for Ubi-Go
#   main.go, api/, internal/  Go HTTP API in front of Ubisoft Services
#   data/                     API keys (gitignored, mounted into the container)

GO              ?= go
BIN_DIR         ?= bin
CONTAINER_NAME  ?= ubi-go-container
COMPOSE_PROJECT ?= ubi-go
SERVICE         ?= ubi-go
IMAGE           ?= ubi-go
DOCKER_COMMAND  ?= /bin/sh
LDFLAGS         := -s -w
# Adds .exe on Windows. Lazy, so go only runs when a target needs it.
API_BIN          = $(BIN_DIR)/ubi-go$(shell $(GO) env GOEXE)

.PHONY: help build run api-key tidy fmt vet test test-cover check clean \
        docker-build up down restart logs ps console docker-scope docker-clean docker-purge

help:
	@echo "Ubi-Go - Available Commands"
	@echo "==========================="
	@echo "  make build           - Build the API binary into $(BIN_DIR)/"
	@echo "  make run             - Run the API from source"
	@echo ""
	@echo "API keys (append DOCKER=1 for the Docker stack):"
	@echo "  make api-key add NAME=my-bot     - Create a key and print it"
	@echo "  make api-key remove NAME=my-bot  - Delete a key"
	@echo "  make api-key list                - Show every key"
	@echo ""
	@echo "  make fmt             - gofmt every Go package"
	@echo "  make vet             - go vet every Go package"
	@echo "  make test            - Run the Go test suite"
	@echo "  make test-cover      - Run the tests and write coverage.html"
	@echo "  make check           - fmt + vet + test"
	@echo "  make tidy            - go mod tidy"
	@echo "  make clean           - Remove build output"
	@echo ""
	@echo "Docker:"
	@echo "  make docker-build    - Build the image"
	@echo "  make up              - Start the stack in the background"
	@echo "  make down            - Stop and remove containers (keeps image and volume)"
	@echo "  make restart         - Restart the stack"
	@echo "  make docker-scope    - List what belongs to this project (safe, read-only)"
	@echo "  make docker-clean    - down + remove the image this project built"
	@echo "  make docker-purge    - docker-clean + the Redis volume (destructive)"
	@echo "  make logs            - Follow the logs"
	@echo "  make ps              - Show container status"
	@echo "  make console         - Shell into the API container"

## -------- local (no containers) --------

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(API_BIN) .
	@echo "Built $(API_BIN)"

run:
	$(GO) run .

# make api-key add NAME=my-bot | make api-key remove NAME=my-bot | make api-key list
# Works on the local data folder, or through the Docker image with DOCKER=1.
ifeq ($(firstword $(MAKECMDGOALS)),api-key)
API_KEY_ACTION := $(wordlist 2,$(words $(MAKECMDGOALS)),$(MAKECMDGOALS))
# Only from the command line: some systems set NAME in the environment.
API_KEY_NAME   := $(if $(filter command,$(firstword $(origin NAME))),$(NAME))
ifeq ($(filter add remove list,$(API_KEY_ACTION)),)
$(error usage: make api-key add NAME=my-bot | make api-key remove NAME=my-bot | make api-key list)
endif
ifneq ($(words $(API_KEY_ACTION)),1)
$(error give one action and pass the name as NAME=my-bot)
endif
ifneq ($(API_KEY_ACTION),list)
ifeq ($(strip $(API_KEY_NAME)),)
$(error which key? make api-key $(API_KEY_ACTION) NAME=my-bot)
endif
endif
# The action is an argument, not a target of its own.
.PHONY: $(API_KEY_ACTION)
$(API_KEY_ACTION):
	@:
endif

# "run --rm" instead of "exec", so it also works while the stack is down.
api-key:
	@$(if $(DOCKER),docker compose run --rm --no-deps $(SERVICE),$(GO) run .) \
		api-key $(API_KEY_ACTION) $(if $(filter add remove,$(API_KEY_ACTION)),"$(API_KEY_NAME)")

tidy:
	$(GO) mod tidy

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

test-cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report written to coverage.html"

check: fmt vet test

clean:
	@rm -rf $(BIN_DIR) coverage.out coverage.html
	@echo "Build output removed"

## -------- docker --------

docker-build:
	docker compose build

up:
	docker compose up -d

down:
	docker compose down

restart:
	docker compose restart

# Read-only: shows exactly what this compose project owns before any teardown.
docker-scope:
	@echo "== containers =="
	@docker ps -a --filter label=com.docker.compose.project=$(COMPOSE_PROJECT) \
		--format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'
	@echo ""
	@echo "== images =="
	@docker compose images
	@echo ""
	@echo "== volumes =="
	@docker volume ls --filter label=com.docker.compose.project=$(COMPOSE_PROJECT)

# As down, plus the image this project built. "--rmi" is not used: "local" skips
# images with a custom tag, and "all" would also remove the shared redis image.
docker-clean:
	docker compose down --remove-orphans
	-docker image rm $(IMAGE)

# As docker-clean, plus the Redis volume. This DELETES the cached stats and the
# saved Ubisoft session. API keys in data/ are kept. The profile is named so the
# volume is removed even when Redis is off in .env.
docker-purge:
	docker compose --profile redis down --remove-orphans --volumes
	-docker image rm $(IMAGE)

logs:
	docker compose logs -f --tail=100

ps:
	docker compose ps

console:
	docker exec -it $(CONTAINER_NAME) $(DOCKER_COMMAND)

.DEFAULT_GOAL := help
