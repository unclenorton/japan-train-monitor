GO ?= go
export CGO_ENABLED := 0
.PHONY: build pi test package

build:
	$(GO) build -o bin/train-monitor .

pi:
	GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags="-s -w" -o bin/train-monitor-arm .
	GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w" -o bin/train-monitor-arm64 .

test:
	$(GO) test ./...
	$(GO) vet ./...

package: pi
	sh deploy/package.sh
