# Makefile — بارآور

.PHONY: all build build-windows build-linux build-frontend test test-accounting test-inventory lint fmt migrate-up migrate-status dev clean

# متغیرها
GO_CMD = go
FRONTEND_DIR = frontend
BIN_DIR = bin
BUILD_DIR = build

# پیش‌فرض
all: build

# --- Build ---

## ساخت بک‌اند (Go)
build:
	$(GO_CMD) build -o $(BIN_DIR)/baravar cmd/baravar/main.go

## ساخت برای ویندوز
build-windows:
	GOOS=windows GOARCH=amd64 $(GO_CMD) build -o $(BIN_DIR)/baravar.exe cmd/baravar/main.go

## ساخت برای لینوکس
build-linux:
	GOOS=linux GOARCH=amd64 $(GO_CMD) build -o $(BIN_DIR)/baravar cmd/baravar/main.go

## ساخت فرانت‌اند
build-frontend:
	cd $(FRONTEND_DIR) && npm run build

## ساخت بسته دسکتاپ با Wails
build-desktop:
	wails build

# --- Development ---

## اجرای محیط توسعه با Wails
dev:
	wails dev

## اجرای بک‌اند
run:
	$(GO_CMD) run cmd/baravar/main.go

# --- Database ---

## اجرای Migration
migrate-up:
	$(GO_CMD) run cmd/baravar/main.go migrate up

## بررسی وضعیت Migration
migrate-status:
	$(GO_CMD) run cmd/baravar/main.go migrate status

## بازگردانی Migration
migrate-down:
	$(GO_CMD) run cmd/baravar/main.go migrate down --steps=1

# --- Testing ---

## اجرای تمام تست‌ها
test:
	$(GO_CMD) test ./...

## تست حسابداری
test-accounting:
	$(GO_CMD) test ./tests/accounting/...

## تست موجودی
test-inventory:
	$(GO_CMD) test ./tests/inventory/...

## تست سناریوی حیاتی فروش-منفی-خرید
test-scenario:
	$(GO_CMD) test ./tests/accounting/ -run TestNegativeInventoryScenario

## بررسی پوشش تست
coverage:
	$(GO_CMD) test -coverprofile=coverage.out ./...
	$(GO_CMD) tool cover -html=coverage.out

# --- Code Quality ---

## بررسی کد
lint:
	$(GO_CMD) vet ./...
	golangci-lint run

## فرمت کد
fmt:
	gofmt -w .
	$(GO_CMD) mod tidy

# --- Cleanup ---

## پاک‌سازی
clean:
	rm -rf $(BIN_DIR) $(BUILD_DIR) coverage.out
	rm -rf $(FRONTEND_DIR)/dist
