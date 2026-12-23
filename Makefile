.DEFAULT_GOAL := help

DOCKER_COMPOSE ?= docker compose
COMPOSE := $(DOCKER_COMPOSE) -f docker-compose.yaml
SERVICES ?=
WAIT_TIMEOUT ?= 180
GOLANGCI_LINT ?= golangci-lint

PROTO_ROOT := proto
MODULE     = $(shell go list -m)
PROTOC     ?= protoc
GOBIN      := $(shell command -v go >/dev/null 2>&1 && go env GOPATH)/bin
SWAG       ?= swag
SWAG_FLAGS := --outputTypes yaml --v3.1

# protoc-gen-go / protoc-gen-go-grpc должны быть в PATH.
export PATH := $(GOBIN):$(PATH)

PROTO_FILES := $(shell find $(PROTO_ROOT) -name '*.proto' | sed 's|^$(PROTO_ROOT)/||' | sort)

.PHONY: help check-env build up migrate down stop logs ps config
.PHONY: lint test test-total check
.PHONY: easyjson proto proto-clean proto-check tools swagger swagger-identity swagger-content swagger-monetization swagger-notification backfill-search-text

help:
	@printf '%s\n' \
	  'make up            Собрать и запустить окружение без загрузки демоданных' \
	  'make migrate       Применить миграции схемы' \
	  'make build         Собрать образы сервисов' \
	  'make lint          Запустить golangci-lint' \
	  'make test          Запустить все Go-тесты' \
	  'make test-total    Итоговое покрытие без моков и protobuf/gRPC-кода' \
	  'make check         Линтер, тесты и проверка сборки Go-приложений' \
	  'make logs          Смотреть логи (SERVICES="identity content")' \
	  'make ps            Показать состояние контейнеров' \
	  'make stop          Остановить контейнеры, сохранив данные' \
	  'make down          Удалить контейнеры и сеть, сохранив тома с данными' \
	  'make config        Проверить конфигурацию Compose'

lint:
	$(GOLANGCI_LINT) run ./...

test:
	go test ./...

# Сохраняем полный профиль; фильтруем только отчёт о покрытии.
# При ошибке тестов выводим их лог и не используем старый профиль.
test-total:
	@go test -coverprofile=coverage.out ./... > coverage_test.out 2>&1 || { cat coverage_test.out; exit 1; }
	@grep -Ev '/mock_|_easyjson\.go:|\.pb\.go:' coverage.out > coverage_filtered.out
	@go tool cover -func=coverage_filtered.out > coverage_summary.out
	@grep '^total:' coverage_summary.out

check: lint test
	go build ./cmd/...

check-env:
	@test -f .env || { echo 'Создайте .env из .env.example и заполните настройки.' >&2; exit 1; }

config: check-env
	$(COMPOSE) config --quiet

build: check-env
	$(COMPOSE) build

up: build
	$(MAKE) migrate
	$(COMPOSE) up -d --no-build

migrate: check-env
	$(COMPOSE) up -d --wait --wait-timeout $(WAIT_TIMEOUT) db
	$(COMPOSE) run --rm --no-deps db_migrate

down: check-env
	$(COMPOSE) down --remove-orphans

stop: check-env
	$(COMPOSE) stop

logs: check-env
	$(COMPOSE) logs --tail=100 -f $(SERVICES)

ps: check-env
	$(COMPOSE) ps -a

# Генерирует Go-код в pkg/proto.
# protoc должен быть установлен отдельно; плагины ставятся make tools.
proto:
	@mkdir -p pkg/proto
	$(PROTOC) -I $(PROTO_ROOT) \
		--go_out=. --go_opt=module=$(MODULE) \
		--go-grpc_out=. --go-grpc_opt=module=$(MODULE) \
		$(PROTO_FILES)

# Проверка, что сгенерированный код не разъехался с proto.
proto-check: proto
	@git diff --exit-code -- pkg/proto

proto-clean:
	rm -rf pkg/proto/identity

tools:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Каждый сервис пишет свою спецификацию в свою папку.
swagger: swagger-identity swagger-content swagger-monetization swagger-notification

swagger-identity:
	@mkdir -p docs/identity
	$(SWAG) init -g cmd/identity/main.go -o docs/identity $(SWAG_FLAGS) --tags auth,profile,authors

swagger-content:
	@mkdir -p docs/content
	$(SWAG) init -g cmd/content/main.go -o docs/content $(SWAG_FLAGS) --tags posts,statistics --exclude internal/monetization

# Пересчитывает post.search_text у существующих постов санитайзером из pkg/sanitizer
backfill-search-text:
	go run ./cmd/backfill-search-text --config-file=configs/content.yaml

swagger-monetization:
	@mkdir -p docs/monetization
	$(SWAG) init -g cmd/monetization/main.go -o docs/monetization $(SWAG_FLAGS) --tags donations,subscriptions,payments,payouts,statistics --exclude internal/content

easyjson:
	easyjson ./internal/identity/dto \
	./internal/content/dto \
	./internal/monetization/dto \
	./internal/notification/dto \
	./internal/contracts/content \
	./internal/contracts/events \
	./internal/contracts/monetization \
	./internal/identity/delivery/http \
	./internal/pkg/payment_provider/yookassa \
	./pkg/cursor \
	./pkg/response

swagger-notification:
	@mkdir -p docs/notification
	$(SWAG) init -g cmd/notification/main.go -o docs/notification $(SWAG_FLAGS) --tags notifications
