SHELL := /bin/bash
APP_NAME := EchoGo
BUILD_DIR := dist/EchoGo-0.1.0-macos_arm64
APP_SRC := $(BUILD_DIR)/$(APP_NAME).app
INSTALL_APP := /Applications/$(APP_NAME).app
REAL_WAV ?= /tmp/say.wav
RUNTIME_DIR := $(HOME)/Library/Application Support/EchoGo/runtime/bin
VOXT_OMNI ?= /Applications/Voxt.app/Contents/Resources/omni/bin

TINYASR_REV := 39021c5372df3d311c9968583c60331e03ab097b
TINYASR_SRC ?= $(HOME)/.cache/echogo/tinyasr-src
TINYASR_DIR := $(HOME)/Library/Application Support/EchoGo/tinyasr

CERT_NAME := EchoGo Dev

.PHONY: deps runtime tinyasr cert check test real-test build deploy run restart clean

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

tinyasr:
	@if [ ! -d "$(TINYASR_SRC)/.git" ]; then git clone https://github.com/dkaraush/tinyasr "$(TINYASR_SRC)"; fi
	cd "$(TINYASR_SRC)" && git fetch origin && git checkout --detach "$(TINYASR_REV)"
	cd "$(TINYASR_SRC)" && cargo build --release --features c-api
	mkdir -p "$(TINYASR_DIR)/bin"
	clang -O2 -I "$(TINYASR_SRC)/include" native/tinyasr/helper.c "$(TINYASR_SRC)/target/release/libtinyasr.a" -o "$(TINYASR_DIR)/bin/tinyasr-helper"
	echo "installed TinyASR helper to $(TINYASR_DIR)/bin/tinyasr-helper"

cert:
	@if security find-identity -v -p codesigning | grep -q "$(CERT_NAME)"; then \
		echo "signing identity ok: $(CERT_NAME)"; \
	else \
		TMP=$$(mktemp -d); \
		openssl req -x509 -newkey rsa:2048 -nodes -keyout "$$TMP/key.pem" -out "$$TMP/cert.pem" -days 3650 \
			-subj "/CN=$(CERT_NAME)" -addext "basicConstraints=critical,CA:FALSE" \
			-addext "keyUsage=critical,digitalSignature" -addext "extendedKeyUsage=critical,codeSigning" 2>/dev/null; \
		openssl pkcs12 -export -legacy -out "$$TMP/cert.p12" -inkey "$$TMP/key.pem" -in "$$TMP/cert.pem" -passout pass:echogo -name "$(CERT_NAME)" 2>/dev/null; \
		security import "$$TMP/cert.p12" -k "$$HOME/Library/Keychains/login.keychain-db" -P echogo -A; \
		security add-trusted-cert -r trustRoot -p codeSign -k "$$HOME/Library/Keychains/login.keychain-db" "$$TMP/cert.pem"; \
		rm -rf "$$TMP"; \
		security find-identity -v -p codesigning | grep "$(CERT_NAME)"; \
	fi

check:
	go tool nsgo check

test:
	go tool nsgo test . ./internal/...

real-test:
	ECHOGO_REAL_WAV=$(REAL_WAV) go tool nsgo test ./internal/omni -run TestRealLiveSession -v

build:
	go tool nsgo build -target macos_arm64

deploy: runtime cert build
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
