# portal 构建脚本
#
# 零第三方依赖,构建不需要联网。

GO      ?= go
BUILD   := build
BINARY  := portal

# 版本信息注入(Git 仓库里取 commit,否则用 "unknown")
VERSION    ?= 1.1.0
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
GO_VERSION ?= $(shell $(GO) version | awk '{print $$3}')

LDFLAGS := -s -w \
	-X 'main.Version=$(VERSION)' \
	-X 'main.commit=$(COMMIT)' \
	-X 'main.buildTime=$(BUILD_TIME)' \
	-X 'main.goVersion=$(GO_VERSION)'

.PHONY: all build build-windows cross test vet fmt fmt-check clean install-deps run-daemon help version

all: build

## build: 构建当前平台二进制到 build/
build:
	@mkdir -p $(BUILD)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BUILD)/$(BINARY) .
	@echo "构建完成: $(BUILD)/$(BINARY)"

## version: 打印构建版本信息
version:
	@echo "version:    $(VERSION)"
	@echo "commit:     $(COMMIT)"
	@echo "build time: $(BUILD_TIME)"
	@echo "go:         $(GO_VERSION)"

## build-windows: 构建 Windows amd64 版本
build-windows:
	@mkdir -p $(BUILD)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BUILD)/$(BINARY).exe .
	@echo "构建完成: $(BUILD)/$(BINARY).exe"

## cross: 交叉编译各平台(仅 Windows 与 Linux)
cross:
	@mkdir -p $(BUILD)
	@for target in windows/amd64 windows/386 linux/amd64 linux/arm64 linux/arm; do \
		os=$${target%/*}; arch=$${target#*/}; ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		out="$(BUILD)/$(BINARY)-$$os-$$arch$$ext"; \
		echo "  $$os/$$arch → $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "$$out" . || exit 1; \
	done
	@echo "交叉编译完成"

## checksums: 生成 SHA256 校验文件(仅覆盖本次构建的产物)
checksums:
	@cd $(BUILD) && rm -f SHA256SUMS && \
		sha256sum $(BINARY) $(BINARY)-linux-* $(BINARY)-windows-* > SHA256SUMS 2>/dev/null || \
		shasum -a 256 $(BINARY) $(BINARY)-linux-* $(BINARY)-windows-* > SHA256SUMS
	@echo "校验文件: $(BUILD)/SHA256SUMS"

## test: 运行全部测试
test:
	$(GO) test ./...

## vet: 静态检查
vet:
	$(GO) vet ./...

## fmt: 格式化
fmt:
	$(GO) fmt ./...

## fmt-check: 检查格式(有未格式化文件则报错)
fmt-check:
	@out=$$(gofmt -l . 2>/dev/null); \
	if [ -n "$$out" ]; then echo "以下文件未格式化:"; echo "$$out"; exit 1; fi; \
	echo "格式检查通过"

## clean: 清理构建产物
clean:
	rm -rf $(BUILD)

## run-daemon: 本地直接跑保活模式(调试用)
run-daemon: build
	$(BUILD)/$(BINARY) run --verbose

## help: 显示可用目标
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## /  /'
