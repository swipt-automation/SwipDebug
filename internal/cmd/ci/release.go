package main

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/sagernet/sing/common"

	"howett.net/plist"
)

const (
	ipaPath               = "build/SwipDebug.ipa"
	tipaPath              = "build/SwipDebug.tipa"
	metadataPath          = "build/metadata.json"
	jailbreakEntitlements = "SwipDebug/Jailbreak.entitlements"
	packageDescription    = "The universal CoreDevice proxy."
)

type metadata struct {
	Version  string        `json:"version"`
	Build    json.Number   `json:"build"`
	Packages []debMetadata `json:"packages,omitempty"`
}

type debMetadata struct {
	Asset   string `json:"asset"`
	Control string `json:"control"`
	Size    int64  `json:"size"`
	MD5     string `json:"md5"`
	SHA1    string `json:"sha1"`
	SHA256  string `json:"sha256"`
	SHA512  string `json:"sha512"`
}

func githubRepository() string {
	return cmp.Or(os.Getenv("GITHUB_REPOSITORY"), "swipt-automation/SwipDebug")
}

func writeMetadata() {
	info := readInfoPlist(ipaPath)
	content, err := json.Marshal(metadata{
		Version: info["CFBundleShortVersionString"].(string),
		Build:   json.Number(info["CFBundleVersion"].(string)),
		Packages: common.Map(debTargets, func(target debTarget) debMetadata {
			return inspectDeb(filepath.Join("build", target.assetName))
		}),
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(metadataPath, append(content, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}

func readInfoPlist(packagePath string) map[string]any {
	archive, err := zip.OpenReader(packagePath)
	if err != nil {
		log.Fatal(err)
	}
	defer archive.Close()
	content, err := fs.ReadFile(&archive.Reader, "Payload/SwipDebug.app/Info.plist")
	if err != nil {
		log.Fatal(err)
	}
	return parsePlist(content)
}

func parsePlist(content []byte) map[string]any {
	var values map[string]any
	if _, err := plist.Unmarshal(content, &values); err != nil {
		log.Fatal(err)
	}
	return values
}
