SHELL := /bin/bash -o pipefail

.PHONY: lib build_ios build_ios_ipa archive_ios_ipa archive_sideload archive_jailbreak ipa tipa deb altstore_icon altstore_source build_example fmt lint
.NOTPARALLEL:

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

archive_ios_ipa: ipa tipa deb

archive_sideload:
	rm -rf build/SwipDebug-Sideload.xcarchive
	xcodebuild archive -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Sideload.xcarchive CODE_SIGNING_ALLOWED=NO | xcbeautify

archive_jailbreak:
	rm -rf build/SwipDebug-Jailbreak.xcarchive
	xcodebuild archive -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Jailbreak.xcarchive CODE_SIGNING_ALLOWED=NO SWIPDEBUG_JAILBREAK_CONDITION=JAILBREAK | xcbeautify

ipa: archive_sideload
tipa deb: archive_jailbreak
ipa tipa deb:
	go run ./internal/cmd/ci package $@

altstore_icon:
	rm -rf build/altstore
	mkdir -p build/altstore
	"$$(xcode-select -p)/../Applications/Icon Composer.app/Contents/Executables/ictool" SwipDebug/Resources/AppIcon.icon \
		--export-image --output-file build/altstore/icon.png --platform iOS --rendition Default --width 568 --height 568 --scale 1 > /dev/null
	# AltStore draws icons on a white background, clipped to a circle or a height/5 corner radius
	# (AltStore fafd76e, AltStore/Components/AppIconImageView.swift:46-65), so the transparent
	# corners and edge highlight of the exported squircle show up as a white border.
	sips --cropToHeightWidth 512 512 build/altstore/icon.png > /dev/null

altstore_source: altstore_icon
	go run ./internal/cmd/ci altstore

build_example:
	xcodebuild build -derivedDataPath build/ExampleDerivedData $(XCODEBUILD_FLAGS) -project Example/SwipDebugExample.xcodeproj -scheme SwipDebugExample -configuration Debug -destination 'generic/platform=iOS' | xcbeautify | grep -A 10 -e "Build Succeeded" -e "BUILD FAILED" -e "❌"
