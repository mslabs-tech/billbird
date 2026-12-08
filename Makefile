.PHONY: run test build docker backup

run: ## lokal starten (http://localhost:8080, Cookies ohne HTTPS)
	ERP_INSECURE_COOKIES=1 ERP_DATA_DIR=./data go run ./cmd/billbird serve

test:
	go vet ./... && go test ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o billbird ./cmd/billbird

docker:
	docker compose build

backup: ## Backup im laufenden Container ins Datenvolume schreiben
	docker compose exec billbird billbird backup /data/backup-$$(date +%F-%H%M).db
