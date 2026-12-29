SHELL := /bin/bash -o pipefail

.PHONY: lib build_ios build_ios_ipa archive_ios_ipa archive_sideload archive_jailbreak ipa tipa deb nightly build_nightly archive_nightly upload fmt lint
.NOTPARALLEL:

SING_FFI ?= ../sing-ffi

PREFIX_MAPPINGS = $$(WORKSPACE_DIR:dir:standardizepath)=/^wt $$(INDEX_DATA_STORE_DIR:dir:standardizepath:dir:standardizepath)=/^dd
XCODEBUILD_CACHE_FLAGS = COMPILATION_CACHE_ENABLE_CACHING=YES \
	SWIFT_ENABLE_PREFIX_MAPPING=YES CLANG_ENABLE_PREFIX_MAPPING=YES \
	'SWIFT_OTHER_PREFIX_MAPPINGS=$(PREFIX_MAPPINGS)' 'CLANG_OTHER_PREFIX_MAPPINGS=$(PREFIX_MAPPINGS)'

ifneq ($(shell command -v xcbeautify),)
XCODEBUILD_LOG = | xcbeautify
XCODEBUILD_SUMMARY = $(XCODEBUILD_LOG) | grep -A 10 -e "Build Succeeded" -e "BUILD FAILED" -e "❌"
endif

lib:
	go -C $(SING_FFI) run ./cmd/sing-ffi build $(CURDIR)/ffi.json

build_ios:
	xcodebuild build $(XCODEBUILD_CACHE_FLAGS) $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Debug -destination 'generic/platform=iOS' $(XCODEBUILD_SUMMARY)

fmt:
	golangci-lint fmt

lint:
	golangci-lint run ./...

build_ios_ipa: lib
	$(MAKE) archive_ios_ipa

archive_ios_ipa: ipa tipa deb

archive_sideload:
	rm -rf build/SwipDebug-Sideload.xcarchive
	xcodebuild archive $(XCODEBUILD_CACHE_FLAGS) $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Sideload.xcarchive CODE_SIGNING_ALLOWED=NO $(XCODEBUILD_LOG)

archive_jailbreak:
	rm -rf build/SwipDebug-Jailbreak.xcarchive
	xcodebuild archive $(XCODEBUILD_CACHE_FLAGS) $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Jailbreak.xcarchive CODE_SIGNING_ALLOWED=NO SWIPDEBUG_JAILBREAK_CONDITION=JAILBREAK $(XCODEBUILD_LOG)

ipa: archive_sideload
tipa deb: archive_jailbreak
ipa tipa deb:
	go run ./internal/cmd/ci package $@

nightly: build_nightly upload

build_nightly:
	bash .github/nightly.sh build

upload:
	bash .github/nightly.sh upload

archive_nightly: XCODEBUILD_FLAGS += MARKETING_VERSION=$(VERSION) CURRENT_PROJECT_VERSION=$(BUILD_NUMBER)
archive_nightly: archive_ios_ipa
	rm -rf build/dSYMs
	ditto build/SwipDebug-Sideload.xcarchive/dSYMs build/dSYMs/Sideload
	ditto build/SwipDebug-Jailbreak.xcarchive/dSYMs build/dSYMs/Jailbreak
	ditto -c -k --keepParent build/dSYMs build/SwipDebug-iOS.dSYMs.zip
	go run ./internal/cmd/ci metadata
