BINARY := server
PACKAGES := ./cmd/... ./internal/...
DEMO := docker compose -f compose.demo.yaml

.PHONY: build frontend run dev dev-ui test race vet lint check docker-build docker-run demo demo-stop e2e bench

build: frontend
	CGO_ENABLED=1 go build -trimpath -o $(BINARY) ./cmd/server

frontend:
	cd dashboard && npm ci --no-audit --no-fund && npm run build

run: build
	./$(BINARY)

dev:
	go run ./cmd/server

dev-ui:
	cd dashboard && npm run dev

test:
	go test -count=1 $(PACKAGES)

race:
	go test -race $(PACKAGES)

vet:
	go vet $(PACKAGES)

lint: vet
	cd dashboard && npm run lint

check: frontend test lint

docker-build:
	docker build -t honkscope:local .

docker-run:
	docker compose up -d --build

demo:
	$(DEMO) up -d --build --wait

demo-stop:
	$(DEMO) down

e2e:
	cd dashboard && npm run e2e

bench:
	go test -run '^$$' -bench BenchmarkQuarter -benchtime=1x -benchmem ./internal/store
