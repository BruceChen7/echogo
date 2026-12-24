SHELL := /bin/bash
APP_NAME := EchoGo
BUILD_DIR := dist/EchoGo-0.1.0-macos_arm64
APP_SRC := $(BUILD_DIR)/$(APP_NAME).app
INSTALL_APP := /Applications/$(APP_NAME).app
REAL_WAV ?= /tmp/say.wav
RUNTIME_DIR := $(HOME)/Library/Application Support/EchoGo/runtime/bin
VOXT_OMNI ?= /Applications/Voxt.app/Contents/Resources/omni/bin

.PHONY: deps runtime check test real-test build deploy run restart clean

deps:
	mise install

runtime:
	@if [ -x "$(RUNTIME_DIR)/qwen3_asr_server" ] && [ -f "$(RUNTIME_DIR)/mlx.metallib" ]; then \
		echo "MLX runtime ok: $(RUNTIME_DIR)"; \
	else \
		test -x "$(VOXT_OMNI)/qwen3_asr_server" || { echo "missing $(VOXT_OMNI)/qwen3_asr_server: install Voxt.app once or set VOXT_OMNI=..." >&2; exit 1; }; \
		mkdir -p "$(RUNTIME_DIR)"; \
		cp -f "$(VOXT_OMNI)/qwen3_asr_server" "$(VOXT_OMNI)/libmlx.dylib" "$(VOXT_OMNI)/libjaccl.dylib" "$(VOXT_OMNI)/mlx.metallib" "$(VOXT_OMNI)"/libsoxr*.dylib "$(RUNTIME_DIR)/"; \
		echo "installed MLX runtime to $(RUNTIME_DIR)"; \
	fi

check:
	go tool nsgo check

test:
	go tool nsgo test . ./internal/...

real-test:
	ECHOGO_REAL_WAV=$(REAL_WAV) go tool nsgo test ./internal/omni -run TestRealLiveSession -v

build:
	go tool nsgo build -target macos_arm64

deploy: runtime build
	pkill -x echogo 2>/dev/null || true
	pkill -x EchoGo 2>/dev/null || true
	rm -rf "$(INSTALL_APP)"
	ditto "$(APP_SRC)" "$(INSTALL_APP)"
	codesign --verify --deep --strict "$(INSTALL_APP)"
	touch "$(INSTALL_APP)"
	/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$(INSTALL_APP)"

run:
	open "$(INSTALL_APP)"

restart: deploy run

clean:
	rm -rf dist .nsgo
