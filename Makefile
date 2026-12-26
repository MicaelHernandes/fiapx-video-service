COVER_PKGS := ./internal/domain/...,./internal/application/...,./internal/interfaces/...
MIN_COVERAGE := 80

.PHONY: coverage-html build test bdd coverage lint run docker

build:
	go build -o bin/video-service ./cmd/video-service

test:
	go test -race ./...

bdd:
	go test -v ./features/...

coverage:
	go test -coverpkg=$(COVER_PKGS) -coverprofile=coverage.out ./...
	@go tool cover -func=coverage.out | awk '/^total:/ { sub("%","",$$3); print "coverage: " $$3 "%"; if ($$3 + 0 < $(MIN_COVERAGE)) { print "coverage below $(MIN_COVERAGE)%"; exit 1 } }'

lint:
	golangci-lint run ./...

docker:
	docker build -t fiapx/video-service:local .

coverage-html: coverage
	go tool cover -html=coverage.out -o coverage.html
