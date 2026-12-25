package main

import (
	"archive/zip"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sagernet/sing/common"

	"howett.net/plist"
)

const (
	ipaPath               = "build/SwipDebug.ipa"
	tipaPath              = "build/SwipDebug.tipa"
	metadataPath          = "build/metadata.json"
	altStorePath          = "build/altstore"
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

type source struct {
	Name       string `json:"name"`
	Identifier string `json:"identifier"`
	SourceURL  string `json:"sourceURL"`
	IconURL    string `json:"iconURL"`
	Website    string `json:"website"`
	Apps       []app  `json:"apps"`
	News       []any  `json:"news"`
}

type app struct {
	Name                 string       `json:"name"`
	BundleIdentifier     string       `json:"bundleIdentifier"`
	DeveloperName        string       `json:"developerName"`
	LocalizedDescription string       `json:"localizedDescription"`
	IconURL              string       `json:"iconURL"`
	Category             string       `json:"category"`
	Versions             []appVersion `json:"versions"`
	AppPermissions       permissions  `json:"appPermissions"`
}

type appVersion struct {
	Version         string `json:"version"`
	AbsoluteVersion string `json:"absoluteVersion,omitempty"`
	BuildVersion    string `json:"buildVersion"`
	Date            string `json:"date"`
	DownloadURL     string `json:"downloadURL"`
	Size            int64  `json:"size"`
	SHA256          string `json:"sha256"`
	MinOSVersion    string `json:"minOSVersion"`
}

type permissions struct {
	Entitlements []string          `json:"entitlements"`
	Privacy      map[string]string `json:"privacy"`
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

func buildAltStoreSource(arguments []string) {
	flags := flag.NewFlagSet("altstore", flag.ExitOnError)
	tag := flags.String("tag", "nightly", "release tag")
	flags.Parse(arguments)
	websiteURL := "https://github.com/" + githubRepository()
	releaseURL := websiteURL + "/releases/download/" + *tag + "/"
	sourceBaseURL := releaseURL
	info := readInfoPlist(ipaPath)
	name := "SwipDebug Nightly"
	channelSuffix := ""
	absoluteVersion := info["CFBundleShortVersionString"].(string)
	if *tag == "nightly" {
		absoluteVersion += " (" + info["CFBundleVersion"].(string) + ")"
	} else {
		name = "SwipDebug"
		channelSuffix = ".stable"
		sourceBaseURL = websiteURL + "/releases/latest/download/"
	}
	publishedAt := time.Now().UTC().Format(time.RFC3339)
	if err := os.MkdirAll(altStorePath, 0o755); err != nil {
		log.Fatal(err)
	}
	content, err := os.ReadFile(jailbreakEntitlements)
	if err != nil {
		log.Fatal(err)
	}
	specs := []struct {
		fileName         string
		identifierSuffix string
		packagePath      string
		info             map[string]any
		entitlements     []string
		absoluteVersion  string
	}{
		{
			fileName:     "altstore.json",
			packagePath:  ipaPath,
			info:         info,
			entitlements: []string{},
		},
		{
			fileName:         "trollapps.json",
			identifierSuffix: ".trollapps",
			packagePath:      tipaPath,
			info:             readInfoPlist(tipaPath),
			entitlements:     slices.Sorted(maps.Keys(parsePlist(content))),
			absoluteVersion:  absoluteVersion,
		},
	}
	for _, spec := range specs {
		file, err := os.Open(spec.packagePath)
		if err != nil {
			log.Fatal(err)
		}
		hash := sha256.New()
		size, err := io.Copy(hash, file)
		file.Close()
		if err != nil {
			log.Fatal(err)
		}
		privacy := make(map[string]string)
		for key, value := range spec.info {
			if description, ok := value.(string); ok && strings.Contains(key, "UsageDescription") {
				privacy[key] = description
			}
		}
		bundleIdentifier := spec.info["CFBundleIdentifier"].(string)
		appSource := source{
			Name:       name,
			Identifier: bundleIdentifier + spec.identifierSuffix + channelSuffix,
			SourceURL:  sourceBaseURL + spec.fileName,
			IconURL:    releaseURL + "icon.png",
			Website:    websiteURL,
			Apps: []app{{
				Name:                 spec.info["CFBundleDisplayName"].(string),
				BundleIdentifier:     bundleIdentifier,
				DeveloperName:        "nekohasekai",
				LocalizedDescription: packageDescription,
				IconURL:              releaseURL + "icon.png",
				Category:             "developer",
				Versions: []appVersion{{
					Version:         spec.info["CFBundleShortVersionString"].(string),
					AbsoluteVersion: spec.absoluteVersion,
					BuildVersion:    spec.info["CFBundleVersion"].(string),
					Date:            publishedAt,
					DownloadURL:     releaseURL + filepath.Base(spec.packagePath),
					Size:            size,
					SHA256:          hex.EncodeToString(hash.Sum(nil)),
					MinOSVersion:    spec.info["MinimumOSVersion"].(string),
				}},
				AppPermissions: permissions{
					Entitlements: spec.entitlements,
					Privacy:      privacy,
				},
			}},
			News: []any{},
		}
		output, err := json.MarshalIndent(appSource, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(altStorePath, spec.fileName), append(output, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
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
