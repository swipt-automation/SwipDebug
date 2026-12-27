package libswipdebug

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

const (
	crashReportLimit      = 10
	crashReportTimeLayout = "2006-01-02T15-04-05Z"
	crashMetadataFile     = "metadata.json"
)

var (
	crashReportsRoot string
	crashOutputs     = []string{"go.log", "native.log", "native.plcrash"}
	crashAttachments = append(crashOutputs, "authorizations.json")
)

type crashMetadata struct {
	AppVersion    string    `json:"appVersion,omitempty"`
	SystemVersion string    `json:"systemVersion,omitempty"`
	OS            string    `json:"os,omitempty"`
	Arch          string    `json:"arch,omitempty"`
	GoVersion     string    `json:"goVersion,omitempty"`
	StartedAt     time.Time `json:"startedAt,omitzero"`
	CrashedAt     time.Time `json:"crashedAt,omitzero"`
}

func (m crashMetadata) save(directory string) error {
	m.StartedAt = m.StartedAt.Truncate(time.Second)
	m.CrashedAt = m.CrashedAt.Truncate(time.Second)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, crashMetadataFile), data, 0o600)
}

func StartCrashReports(root, appVersion, systemVersion string, previousCrashTimeMillis int64) (string, error) {
	debug.SetTraceback("all")
	root, err := filepath.Abs(root)
	if err != nil {
		return "", E.Cause(err, "resolve crash reports directory")
	}
	crashReportsRoot = root
	pending := filepath.Join(root, "pending")
	archived, err := archivePendingCrash(pending, previousCrashTimeMillis)
	if err != nil {
		return "", E.Cause(err, "archive crash report")
	}
	err = os.MkdirAll(pending, 0o700)
	if err != nil {
		return "", E.Cause(err, "create pending crash report")
	}
	metadata := crashMetadata{
		AppVersion:    appVersion,
		SystemVersion: systemVersion,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		GoVersion:     runtime.Version(),
		StartedAt:     time.Now().UTC(),
	}
	file, err := os.OpenFile(filepath.Join(pending, "go.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", E.Cause(err, "open crash output")
	}
	err = debug.SetCrashOutput(file, debug.CrashOptions{})
	_ = file.Close()
	if err != nil {
		return "", E.Cause(err, "set crash output")
	}
	err = metadata.save(pending)
	if err != nil {
		return "", E.Cause(err, "save crash metadata")
	}
	return archived, nil
}

func crashAttachment(directory, name string) os.FileInfo {
	info, err := os.Lstat(filepath.Join(directory, name))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil
	}
	return info
}

func archivePendingCrash(pending string, previousCrashTimeMillis int64) (string, error) {
	var crashedAt time.Time
	for _, name := range crashOutputs {
		info := crashAttachment(pending, name)
		if info != nil && info.ModTime().After(crashedAt) {
			crashedAt = info.ModTime().UTC()
		}
	}
	if crashedAt.IsZero() {
		return "", nil
	}
	if previousCrashTimeMillis > 0 {
		crashedAt = time.UnixMilli(previousCrashTimeMillis).UTC()
	}
	var metadata crashMetadata
	data, err := os.ReadFile(filepath.Join(pending, crashMetadataFile))
	if err == nil {
		_ = json.Unmarshal(data, &metadata)
	}
	metadata.CrashedAt = crashedAt
	err = metadata.save(pending)
	if err != nil {
		return "", err
	}
	base := filepath.Join(crashReportsRoot, crashedAt.Format(crashReportTimeLayout))
	destination := base
	for suffix := 1; ; suffix++ {
		_, err = os.Lstat(destination)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return "", err
		}
		destination = base + "-" + strconv.Itoa(suffix)
	}
	err = os.Rename(pending, destination)
	if err != nil {
		return "", err
	}
	if reports, err := ListCrashReports(); err == nil && len(reports) > crashReportLimit {
		reports = slices.DeleteFunc(reports, func(report *CrashReport) bool { return report.directory == destination })
		for _, report := range reports[crashReportLimit-1:] {
			_ = report.Delete()
		}
	}
	return destination, nil
}

type CrashReport struct {
	Name      string
	CrashedAt int64
	IsRead    bool

	directory string
	files     []string
}

type CrashFile struct {
	Name     string
	IsBinary bool
}

func ListCrashReports() ([]*CrashReport, error) {
	entries, err := os.ReadDir(crashReportsRoot)
	if err != nil {
		return nil, E.Cause(err, "list crash reports")
	}
	var reports []*CrashReport
	slices.Reverse(entries)
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || len(name) < len(crashReportTimeLayout) {
			continue
		}
		crashedAt, err := time.Parse(crashReportTimeLayout, name[:len(crashReportTimeLayout)])
		if err != nil {
			continue
		}
		directory := filepath.Join(crashReportsRoot, name)
		if crashAttachment(directory, crashMetadataFile) == nil {
			continue
		}
		_, err = os.Stat(filepath.Join(directory, ".read"))
		report := &CrashReport{
			Name:      name,
			CrashedAt: crashedAt.UnixMilli(),
			IsRead:    err == nil,
			directory: directory,
			files:     []string{crashMetadataFile},
		}
		for _, file := range crashAttachments {
			if crashAttachment(directory, file) != nil {
				report.files = append(report.files, file)
			}
		}
		reports = append(reports, report)
	}
	return reports, nil
}

func DeleteAllCrashReports() error {
	reports, err := ListCrashReports()
	if err != nil {
		return err
	}
	for _, report := range reports {
		err = E.Errors(err, report.Delete())
	}
	return err
}

func (r *CrashReport) MarkRead() error {
	err := os.WriteFile(filepath.Join(r.directory, ".read"), nil, 0o600)
	if err != nil {
		return E.Cause(err, "mark crash report read")
	}
	r.IsRead = true
	return nil
}

func (r *CrashReport) Delete() error {
	return os.RemoveAll(r.directory)
}

func (r *CrashReport) Files() []CrashFile {
	return common.Map(r.files, func(name string) CrashFile {
		return CrashFile{Name: name, IsBinary: name == "native.plcrash"}
	})
}

func (r *CrashReport) ReadText(index int32) (string, error) {
	data, err := os.ReadFile(filepath.Join(r.directory, r.files[index]))
	if err != nil {
		return "", E.Cause(err, "read crash report")
	}
	return strings.ToValidUTF8(string(data), "\uFFFD"), nil
}

func (r *CrashReport) Export(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return E.Cause(err, "create crash archive")
	}
	writer := zip.NewWriter(file)
	for _, name := range r.files {
		var output io.Writer
		output, err = writer.Create(r.Name + "/" + name)
		if err != nil {
			break
		}
		var source *os.File
		source, err = os.Open(filepath.Join(r.directory, name))
		if err != nil {
			break
		}
		_, err = io.Copy(output, source)
		_ = source.Close()
		if err != nil {
			break
		}
	}
	err = E.Errors(err, writer.Close(), file.Close())
	if err != nil {
		_ = os.Remove(path)
		return E.Cause(err, "export crash report")
	}
	return nil
}
