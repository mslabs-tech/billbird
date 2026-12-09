.PHONY: run test build docker backup

run: ## lokal starten (http://localhost:8080, Cookies ohne HTTPS); liest eine vorhandene .env
	@if [ -f .env ]; then \
		while IFS= read -r line || [ -n "$$line" ]; do \
			case "$$line" in ''|'#'*|COMPOSE_*|BILLBIRD_DOMAIN=*|BILLBIRD_VERSION=*) continue;; esac; \
			printenv "$${line%%=*}" >/dev/null && continue; \
			export "$$line"; \
		done < .env; \
	fi; \
	ERP_INSECURE_COOKIES=1 ERP_DATA_DIR=./data exec go run ./cmd/billbird serve

test:
	go vet ./... && go test ./...

VERSION ?= dev

build: ## Programm bauen; Release-Version mit: make build VERSION=0.1.0
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X billbird/internal/buildinfo.Version=$(VERSION)" -o billbird ./cmd/billbird

docker: ## Image selbst aus dem Quelltext bauen (statt des fertigen Images)
	docker compose -f docker-compose.yml -f docker-compose.build.yml build

backup: ## Backup im laufenden Container ins Datenvolume schreiben
	docker compose exec billbird billbird backup /data/backup-$$(date +%F-%H%M).db
