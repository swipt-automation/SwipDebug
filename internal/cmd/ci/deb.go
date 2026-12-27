package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
)

const maintainer = "nekohasekai <i@sekai.icu>"

type debTarget struct {
	architecture  string
	installPrefix string
	rootfsPrefix  string
	assetName     string
}

var debTargets = []debTarget{
	{architecture: "iphoneos-arm64", installPrefix: "/var/jb", assetName: "SwipDebug-iphoneos-arm64.deb"},
	{architecture: "iphoneos-arm64e", rootfsPrefix: "/rootfs", assetName: "SwipDebug-iphoneos-arm64e.deb"},
}

func packageDebs(appDir string, info map[string]any) error {
	version := info["CFBundleShortVersionString"].(string) + "~nightly." + info["CFBundleVersion"].(string)
	for _, target := range debTargets {
		if err := packageDeb(appDir, info, version, target); err != nil {
			return E.Cause(err, "write ", target.assetName)
		}
	}
	return nil
}

func packageDeb(appDir string, info map[string]any, version string, target debTarget) error {
	modTime := time.Now().UTC()
	bundleID := info["CFBundleIdentifier"].(string)
	installedApp := target.installPrefix + "/Applications/" + filepath.Base(appDir)
	var installedSize int64
	data, err := writeTarGz(func(tarWriter *tar.Writer) error {
		directories := []string{"./"}
		for segment := range strings.SplitSeq(strings.Trim(filepath.Dir(installedApp), "/"), "/") {
			directories = append(directories, directories[len(directories)-1]+segment+"/")
		}
		for _, directory := range directories {
			err := tarWriter.WriteHeader(tarHeader(tar.TypeDir, directory, 0o755, modTime))
			if err != nil {
				return err
			}
		}
		return filepath.WalkDir(appDir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			relativePath, err := filepath.Rel(appDir, path)
			if err != nil {
				return err
			}
			name := "." + installedApp
			if relativePath != "." {
				name += "/" + filepath.ToSlash(relativePath)
			}
			fileInfo, err := entry.Info()
			if err != nil {
				return err
			}
			mode := fileInfo.Mode()
			switch {
			case mode.IsDir():
				return tarWriter.WriteHeader(tarHeader(tar.TypeDir, name+"/", 0o755, modTime))
			case mode&fs.ModeSymlink != 0:
				header := tarHeader(tar.TypeSymlink, name, 0o755, modTime)
				header.Linkname, err = os.Readlink(path)
				if err != nil {
					return err
				}
				return tarWriter.WriteHeader(header)
			}
			header := tarHeader(tar.TypeReg, name, 0o644, modTime)
			if mode&0o111 != 0 {
				header.Mode = 0o755
			}
			header.Size = fileInfo.Size()
			installedSize += header.Size
			err = tarWriter.WriteHeader(header)
			if err != nil {
				return err
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = io.Copy(tarWriter, file)
			return err
		})
	})
	if err != nil {
		return err
	}
	control := fmt.Sprintf(`Package: %s
Name: %s
Version: %s
Architecture: %s
Maintainer: %s
Author: %s
Section: Development
Priority: optional
Depends: firmware (>= %s), uikittools
Installed-Size: %d
Homepage: https://github.com/%s
Description: %s
`,
		strings.ToLower(bundleID),
		info["CFBundleDisplayName"].(string),
		version,
		target.architecture,
		maintainer,
		maintainer,
		info["MinimumOSVersion"].(string),
		(installedSize+1023)/1024,
		githubRepository(),
		packageDescription,
	)
	// Dopamine refuses to jailbreak while an app in /var/containers/Bundle/Application has the
	// CFBundleIdentifier of an app in the jailbreak's /Applications, reading each Info.plist from disk
	// (Dopamine 5b1d2c1, Application/Dopamine/Jailbreak/DOJailbreaker.m:466-505). AltStore and
	// SideStore install under a suffixed CFBundleIdentifier and keep the original one as
	// ALTBundleIdentifier in Info.plist; MobileContainerManager records the installed identifier as
	// MCMMetadataIdentifier in the container's binary .com.apple.mobile_container_manager.metadata.plist.
	postinst := fmt.Sprintf(`#!/bin/sh
if [ "$1" = configure ]; then
	for app in %[1]s/private/var/containers/Bundle/Application/*/*.app; do
		if LC_ALL=C grep -qsF "$(printf '%[2]s')%[3]s" "${app%%/*}/.com.apple.mobile_container_manager.metadata.plist"; then
			uicache -u "$app"
			rm -rf "${app%%/*}"
		fi
	done
	uicache -p %[4]s
fi
`, target.rootfsPrefix, binaryPlistStringMarker(len(bundleID)), bundleID, installedApp)
	prerm := fmt.Sprintf(`#!/bin/sh
if [ "$1" = remove ] || [ "$1" = deconfigure ]; then
	uicache -u %s
fi
`, installedApp)
	return writeDeb(filepath.Join("build", target.assetName), []controlFile{
		{"control", 0o644, control},
		{"postinst", 0o755, postinst},
		{"prerm", 0o755, prerm},
	}, data)
}

func binaryPlistStringMarker(length int) string {
	if length < 15 {
		return fmt.Sprintf(`\%03o`, 0x50|length)
	}
	return fmt.Sprintf(`_\020\%03o`, length)
}

type controlFile struct {
	name    string
	mode    int64
	content string
}

func writeDeb(outputPath string, files []controlFile, data []byte) error {
	modTime := time.Now().UTC()
	controlArchive, err := writeTarGz(func(tarWriter *tar.Writer) error {
		err := tarWriter.WriteHeader(tarHeader(tar.TypeDir, "./", 0o755, modTime))
		if err != nil {
			return err
		}
		for _, file := range files {
			header := tarHeader(tar.TypeReg, "./"+file.name, file.mode, modTime)
			header.Size = int64(len(file.content))
			err = tarWriter.WriteHeader(header)
			if err != nil {
				return err
			}
			_, err = io.WriteString(tarWriter, file.content)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	writeArMember(&deb, "debian-binary", modTime, []byte("2.0\n"))
	writeArMember(&deb, "control.tar.gz", modTime, controlArchive)
	writeArMember(&deb, "data.tar.gz", modTime, data)
	return os.WriteFile(outputPath, deb.Bytes(), 0o644)
}

func writeTarGz(write func(tarWriter *tar.Writer) error) ([]byte, error) {
	var output bytes.Buffer
	gzipWriter, err := gzip.NewWriterLevel(&output, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	tarWriter := tar.NewWriter(gzipWriter)
	err = write(tarWriter)
	if err != nil {
		return nil, err
	}
	err = tarWriter.Close()
	if err != nil {
		return nil, err
	}
	err = gzipWriter.Close()
	if err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func tarHeader(typeFlag byte, name string, mode int64, modTime time.Time) *tar.Header {
	return &tar.Header{
		Typeflag: typeFlag,
		Name:     name,
		Mode:     mode,
		Uname:    "root",
		Gname:    "wheel",
		ModTime:  modTime,
		Format:   tar.FormatGNU,
	}
}

func writeArMember(output *bytes.Buffer, name string, modTime time.Time, body []byte) {
	fmt.Fprintf(output, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", name, modTime.Unix(), 0, 0, "100644", len(body))
	output.Write(body)
	if len(body)%2 != 0 {
		output.WriteByte('\n')
	}
}

func readDebControl(debPath string) []controlFile {
	data, err := exec.Command("ar", "p", debPath, "control.tar.gz").Output()
	if err != nil {
		log.Fatal(E.Cause(err, "read control.tar.gz from ", debPath))
	}
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	defer reader.Close()
	archive := tar.NewReader(reader)
	var files []controlFile
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			log.Fatal(err)
		}
		files = append(files, controlFile{filepath.Clean(header.Name), header.Mode, string(content)})
	}
	return files
}

func inspectDeb(debPath string) debMetadata {
	data, err := os.ReadFile(debPath)
	if err != nil {
		log.Fatal(err)
	}
	var control string
	for _, file := range readDebControl(debPath) {
		if file.name == "control" {
			control = strings.TrimSpace(file.content)
			break
		}
	}
	if control == "" {
		log.Fatal("missing control in ", debPath)
	}
	return debMetadata{
		Asset:   filepath.Base(debPath),
		Control: control,
		Size:    int64(len(data)),
		MD5:     fmt.Sprintf("%x", md5.Sum(data)),
		SHA1:    fmt.Sprintf("%x", sha1.Sum(data)),
		SHA256:  fmt.Sprintf("%x", sha256.Sum256(data)),
		SHA512:  fmt.Sprintf("%x", sha512.Sum512(data)),
	}
}

func restampDebs() {
	version := readInfoPlist(ipaPath)["CFBundleShortVersionString"].(string)
	for _, target := range debTargets {
		debPath := filepath.Join("build", target.assetName)
		files := readDebControl(debPath)
		for i, file := range files {
			if file.name != "control" {
				continue
			}
			lines := strings.Split(file.content, "\n")
			for j, line := range lines {
				if strings.HasPrefix(line, "Version: ") {
					lines[j] = "Version: " + version
					break
				}
			}
			files[i].content = strings.Join(lines, "\n")
		}
		data, err := exec.Command("ar", "p", debPath, "data.tar.gz").Output()
		if err != nil {
			log.Fatal(E.Cause(err, "read data.tar.gz from ", debPath))
		}
		if err := writeDeb(debPath, files, data); err != nil {
			log.Fatal(err)
		}
	}
}
