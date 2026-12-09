.PHONY: setup build run dev-backend dev-web test clean

setup:
	./start.sh --setup-only

build:
	cd web && npm run build
	mkdir -p backend/bin
	cd backend && go build -o bin/kikobot ./cmd/kikobot

run:
	./start.sh

rebuild:
	./start.sh --rebuild

dev-backend:
	cd backend && go run ./cmd/kikobot

dev-web:
	cd web && npm run dev

test:
	cd backend && go test -v ./...
	cd web && npm run typecheck

clean:
	rm -rf backend/bin web/dist
