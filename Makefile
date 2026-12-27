SHELL := /bin/bash -o pipefail

.PHONY: lib build_ios build_ios_ipa archive_ios_ipa archive_sideload archive_jailbreak ipa tipa deb icon build_example fmt lint
.NOTPARALLEL:

SING_FFI ?= ../sing-ffi

ifneq ($(shell command -v xcbeautify),)
XCODEBUILD_LOG = | xcbeautify
XCODEBUILD_SUMMARY = $(XCODEBUILD_LOG) | grep -A 10 -e "Build Succeeded" -e "BUILD FAILED" -e "❌"
endif

lib:
	go -C $(SING_FFI) run ./cmd/sing-ffi build $(CURDIR)/ffi.json

build_ios:
	xcodebuild build -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Debug -destination 'generic/platform=iOS' $(XCODEBUILD_SUMMARY)

fmt:
	golangci-lint fmt

lint:
	golangci-lint run ./...

build_ios_ipa: lib
	$(MAKE) archive_ios_ipa

archive_ios_ipa: ipa tipa deb

archive_sideload:
	rm -rf build/SwipDebug-Sideload.xcarchive
	xcodebuild archive -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Sideload.xcarchive CODE_SIGNING_ALLOWED=NO $(XCODEBUILD_LOG)

archive_jailbreak:
	rm -rf build/SwipDebug-Jailbreak.xcarchive
	xcodebuild archive -derivedDataPath build/DerivedData $(XCODEBUILD_FLAGS) -scheme SwipDebug -configuration Release -destination 'generic/platform=iOS' -archivePath build/SwipDebug-Jailbreak.xcarchive CODE_SIGNING_ALLOWED=NO SWIPDEBUG_JAILBREAK_CONDITION=JAILBREAK $(XCODEBUILD_LOG)

ipa: archive_sideload
tipa deb: archive_jailbreak
ipa tipa deb:
	go run ./internal/cmd/ci package $@

icon:
	"$$(xcode-select -p)/../Applications/Icon Composer.app/Contents/Executables/ictool" SwipDebug/Resources/AppIcon.icon \
		--export-image --output-file .github/icon.png --platform iOS --rendition Default --width 568 --height 568 --scale 1 > /dev/null
	# AltStore draws icons on a white background, clipped to a circle or a height/5 corner radius
	# (AltStore fafd76e, AltStore/Components/AppIconImageView.swift:46-65), so the transparent
	# corners and edge highlight of the exported squircle show up as a white border.
	sips --cropToHeightWidth 512 512 .github/icon.png > /dev/null

build_example:
	xcodebuild build -derivedDataPath build/ExampleDerivedData $(XCODEBUILD_FLAGS) -project Example/SwipDebugExample.xcodeproj -scheme SwipDebugExample -configuration Debug -destination 'generic/platform=iOS' $(XCODEBUILD_SUMMARY)
