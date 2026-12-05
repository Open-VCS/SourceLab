default:
    @just --list

build:
    npm --prefix apps/web run build
    go build -o .data/bin/sourcelab ./cmd/sourcelab

dev:
    npm --prefix apps/web run build
    SOURCELAB_WEB_DIR=apps/web/build SOURCELAB_PUBLIC_URL=http://localhost:8080 go run ./cmd/sourcelab

test:
    go test ./...
    npm --prefix apps/web test

test-lore:
    bash scripts/test-go-lore.sh

check:
    go vet ./...
    npm --prefix apps/web run check
