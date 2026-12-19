# Makefile — بارآور
#
# جریان کاری روی میزبان (مخزن اصلی: ~/Projects/baaravar):
#   make build          باینری سرور
#   make serve          اجرای محلی روی http://127.0.0.1:8080
#   make test           همه تست‌های Go
#   make e2e            آزمون مرورگری Playwright (نیازمند سرور در حال اجرا)
#   make release        بسته انتشار tar.gz
#   make desktop        بسته دسکتاپ Wails

.PHONY: all build build-frontend serve test test-race e2e lint fmt migrate-up \
        health backup release package desktop test-desktop clean

GO_CMD = go
FRONTEND_DIR = frontend
BIN_DIR = bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

all: build

# --- Build ---

build:
	$(GO_CMD) build -o $(BIN_DIR)/baravar ./cmd/baravar

build-frontend:
	cd $(FRONTEND_DIR) && npm run build

# --- Run ---

serve: build build-frontend
	$(BIN_DIR)/baravar serve --port 8080 --host 127.0.0.1 --web frontend/dist

# --- Test ---

test:
	$(GO_CMD) test ./...

test-race:
	$(GO_CMD) test -race -count=1 -timeout 40m ./...

## آزمون مرورگری؛ سرور باید در حال اجرا باشد (make serve)
e2e:
	cd $(FRONTEND_DIR) && BASE_URL=http://127.0.0.1:8080 npx playwright test

## بررسی تبدیل تاریخ شمسی
test-jalali:
	cd $(FRONTEND_DIR) && npm run check:jalali

# --- Quality ---

lint:
	$(GO_CMD) vet ./...
	@test -z "$$(gofmt -l .)" || (echo "فایل‌های بدون gofmt:"; gofmt -l .; exit 1)

fmt:
	gofmt -w .
	$(GO_CMD) mod tidy

# --- Database / Ops ---

migrate-up:
	$(GO_CMD) run ./cmd/baravar migrate up

health:
	$(GO_CMD) run ./cmd/baravar health-check

backup:
	$(GO_CMD) run ./cmd/baravar backup

# --- Release ---

release:
	VERSION=$(VERSION) ./scripts/build-release.sh

desktop:
	./scripts/build-desktop.sh

## ساخت بسته نصب (tar.gz/zip/deb) — VERSION=0.2.0 make package
package:
	./scripts/package.sh

## آزمون پنجره دسکتاپ در Xvfb (نیازمند Xvfb/xdotool/imagemagick)
test-desktop:
	./scripts/test-desktop-headless.sh

clean:
	rm -rf $(BIN_DIR) dist coverage.out
	rm -rf $(FRONTEND_DIR)/dist
