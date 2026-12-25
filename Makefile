SHELL := /bin/bash -o pipefail

.PHONY: lib build_ios build_ios_ipa archive_ios_ipa build_example fmt lint

SING_FFI ?= ../sing-ffi

lib:
	go -C $(SING_FFI) run ./cmd/sing-ffi build $(CURDIR)/ffi.json

build_ios:
	xcodebuild build -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Debug -destination 'generic/platform=iOS' | xcbeautify | grep -A 10 -e "Build Succeeded" -e "BUILD FAILED" -e "❌"

fmt:
	golangci-lint fmt

lint:
	golangci-lint run ./...

build_ios_ipa: lib
	$(MAKE) archive_ios_ipa

archive_ios_ipa:
	rm -rf build/SwipDebug.xcarchive build/Payload build/SwipDebug.ipa
	xcodebuild archive -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug.xcarchive CODE_SIGNING_ALLOWED=NO | xcbeautify
	mkdir build/Payload
	cp -R build/SwipDebug.xcarchive/Products/Applications/SwipDebug.app build/Payload/
	cd build && zip -qry SwipDebug.ipa Payload
	rm -rf build/Payload

build_example:
	xcodebuild build -derivedDataPath build/ExampleDerivedData $(XCODEBUILD_FLAGS) -project Example/SwipDebugExample.xcodeproj -scheme SwipDebugExample -configuration Debug -destination 'generic/platform=iOS' | xcbeautify | grep -A 10 -e "Build Succeeded" -e "BUILD FAILED" -e "❌"
