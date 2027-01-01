APP := api
BIN_DIR := bin

.PHONY: up down test test-docker lint migrate-status build vet fmt

up:
	docker compose up --build -d

down:
	docker compose --profile test down -v --remove-orphans

test:
	go test ./...

test-docker:
	docker compose --profile test up --abort-on-container-exit --exit-code-from tests tests; \
	status=$$?; \
	docker compose --profile test down --volumes --remove-orphans; \
	exit $$status

lint:
	go vet ./...

migrate-status:
	docker compose exec -T postgres psql -U music -d music -c "SELECT version_id, is_applied, tstamp FROM goose_db_version ORDER BY id DESC;"

build:
	go build -o $(BIN_DIR)/$(APP) ./cmd/api

vet:
	go vet ./...

fmt:
	go fmt ./...
