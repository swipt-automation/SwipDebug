package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"

	"howett.net/plist"
)

func packageArtifact(format string) error {
	var archive, output string
	switch format {
	case "ipa":
		archive, output = "build/SwipDebug-Sideload.xcarchive", ipaPath
	case "tipa", "deb":
		archive, output = "build/SwipDebug-Jailbreak.xcarchive", tipaPath
	default:
		return E.New("unknown package format: ", format)
	}
	staging, err := os.MkdirTemp("build", "package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	appDir := filepath.Join(staging, "Payload/SwipDebug.app")
	err = os.CopyFS(appDir, os.DirFS(filepath.Join(archive, "Products/Applications/SwipDebug.app")))
	if err != nil {
		return err
	}
	infoPath := filepath.Join(appDir, "Info.plist")
	content, err := os.ReadFile(infoPath)
	if err != nil {
		return err
	}
	var info map[string]any
	if _, err = plist.Unmarshal(content, &info); err != nil {
		return err
	}
	if format != "ipa" {
		// For System apps, UserNotificationsServer/UserNotificationsCore only creates a default data provider
		// when SBAppUsesLocalNotifications or UNUserNotificationCenter is present, and with KettleTCC enabled
		// (iOS 16.4+) suppresses the authorization prompt only when UNSuppressUserAuthorizationPrompt is true
		// (UserNotificationsServer 20E247, +[UNSNotificationSourceDescription applicationSourceDescriptionWithApplication:]
		// 0x1f0ec0fb4, -[UNSNotificationSourceDescription setSystemPropertiesFromDictionary:bundle:] 0x1f0ec042c;
		// UserNotificationsCore 24A446, 0x20321ae9c, 0x20321b850).
		info["UNUserNotificationCenter"] = map[string]any{
			"UNSuppressUserAuthorizationPrompt": true,
			"UNAutomaticallyShowSettings":       true,
			"UNDefaultSettings": map[string]any{
				"UNSettingAlerts":             true,
				"UNSettingSounds":             true,
				"UNSettingLockScreen":         true,
				"UNSettingNotificationCenter": true,
			},
		}
		if format == "tipa" {
			// TrollApps compares only CFBundleShortVersionString against version and ignores CFBundleVersion
			// (TrollApps RepoManager.swift:349-360, Apps.swift:47-50).
			info["CFBundleShortVersionString"] = info["CFBundleShortVersionString"].(string) + "." + info["CFBundleVersion"].(string)
		}
		content, err = plist.Marshal(info, plist.BinaryFormat)
		if err != nil {
			return err
		}
		if err = os.WriteFile(infoPath, content, 0o644); err != nil {
			return err
		}
	}
	if err = signBundle(appDir, format != "ipa"); err != nil {
		return err
	}
	if format == "deb" {
		return packageDebs(appDir, info)
	}
	command := exec.Command("/usr/bin/zip", "-qry", filepath.Base(output), "Payload")
	command.Dir = staging
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err = command.Run(); err != nil {
		return E.Cause(err, "zip ", output)
	}
	return os.Rename(filepath.Join(staging, filepath.Base(output)), output)
}

func signBundle(appDir string, jailbreak bool) error {
	sign := func(args ...string) error {
		command := exec.Command("/usr/bin/codesign", append([]string{"--force", "--sign", "-", "--timestamp=none"}, args...)...)
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr
		return command.Run()
	}
	// Embedded Swift compatibility dylibs carry Apple's signature, which jailbroken iOS rejects outside system paths.
	frameworksDir := filepath.Join(appDir, "Frameworks")
	entries, err := os.ReadDir(frameworksDir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".dylib") || strings.HasSuffix(entry.Name(), ".framework") {
			if err := sign(filepath.Join(frameworksDir, entry.Name())); err != nil {
				return err
			}
		}
	}
	if jailbreak {
		return sign("--entitlements", jailbreakEntitlements, appDir)
	}
	return sign(appDir)
}
