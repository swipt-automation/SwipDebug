import LibSwipDebug
import SwiftUI
import UIKit

struct CrashReportLink: View {
    @State private var unreadCount = 0

    var body: some View {
        NavigationLink {
            CrashReportListView()
        } label: {
            Label("Crash Report", systemImage: "ladybug.fill")
                .badge(unreadCount)
        }
        .task {
            unreadCount = await Task.detached(priority: .utility) {
                (try? listCrashReports().count { $0?.isRead == false }) ?? 0
            }.value
        }
    }
}

nonisolated private struct CrashReportEntry: Identifiable, Sendable {
    let id: String
    let date: Date
    let source: CrashReport
    let files: [CrashFile]

    @concurrent static func list() async throws -> [Self] {
        try listCrashReports().compactMap { report in
            guard let report else { return nil }
            let date = Date(timeIntervalSince1970: Double(report.crashedAt) / 1000)
            return Self(id: report.name, date: date, source: report, files: report.files())
        }
    }

    @concurrent func archive() async throws -> URL {
        let directory = URL.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let url = directory.appending(path: "SwipDebug-\(id).zip")
        do {
            try source.export(url.path)
            return url
        } catch {
            try? FileManager.default.removeItem(at: directory)
            throw error
        }
    }
}

struct CrashReportListView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var reports: [CrashReportEntry]?
    @State private var confirmingDeleteAll = false
    @State private var isDeleting = false

    var body: some View {
        List(reports ?? []) { report in
            NavigationLink {
                CrashReportDetailView(report: report)
            } label: {
                let isRead = report.source.isRead
                HStack(spacing: 8) {
                    Circle()
                        .fill(isRead ? Color.clear : Color.blue)
                        .frame(width: 10, height: 10)
                        .accessibilityHidden(true)
                    Text(report.date, format: .dateTime.year().month().day().hour().minute().second())
                        .fontWeight(isRead ? .regular : .semibold)
                }
                .accessibilityValue(isRead ? Text(verbatim: "") : Text("Unread"))
            }
        }
        .overlay {
            if reports == nil {
                ProgressView()
            } else if reports?.isEmpty == true {
                ContentUnavailableView("No Crash Reports", systemImage: "ladybug.fill")
            }
        }
        .navigationTitle("Crash Report")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let reports, !reports.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button("Delete All", systemImage: "trash", role: .destructive) {
                            confirmingDeleteAll = true
                        }
                    } label: {
                        Label("Others", systemImage: "ellipsis")
                    }
                    .confirmationDialog("Delete All?", isPresented: $confirmingDeleteAll, titleVisibility: .visible) {
                        Button("Delete All", role: .destructive) {
                            Task { await deleteAll() }
                        }
                    }
                }
            }
        }
        .disabled(isDeleting)
        .task { await loadReports() }
    }

    private func loadReports() async {
        do {
            reports = try await CrashReportEntry.list()
        } catch {
            ErrorAlert.shared.report(AlertState(String(localized: "Couldn’t Load Crash Reports"), error: error, onDismiss: { dismiss() }))
        }
    }

    private func deleteAll() async {
        isDeleting = true
        defer { isDeleting = false }
        do {
            try await Task.detached(priority: .userInitiated) { try deleteAllCrashReports() }.value
            reports = []
        } catch {
            await loadReports()
            ErrorAlert.shared.report(String(localized: "Couldn’t Delete All Reports"), error: error)
        }
    }
}

private struct CrashReportDetailView: View {
    let report: CrashReportEntry

    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var confirmingDelete = false
    @State private var isPreparingShare = false
    @State private var shareSheet: CrashReportShareSheet?

    var body: some View {
        let title = report.date.formatted(.dateTime.year().month().day().hour().minute().second().locale(locale))
        Form {
            Section("Files") {
                ForEach(report.files.indices, id: \.self) { index in
                    let file = report.files[index]
                    if file.isBinary {
                        Text(verbatim: file.name)
                    } else {
                        let name = displayName(for: file.name)
                        NavigationLink(name) {
                            CrashReportFileView(report: report, index: index, title: name)
                        }
                    }
                }
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .principal) {
                VStack(spacing: 0) {
                    Text(report.date, format: .dateTime.year().month().day())
                        .font(.headline)
                    Text(report.date, format: .dateTime.hour().minute().second())
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                .lineLimit(1)
                .minimumScaleFactor(0.75)
                .accessibilityElement(children: .combine)
            }
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button("Share", systemImage: "square.and.arrow.up") {
                    Task { await share() }
                }
                .disabled(isPreparingShare)
                Button("Delete", systemImage: "trash", role: .destructive) {
                    confirmingDelete = true
                }
                .disabled(isPreparingShare)
                .confirmationDialog("Delete “\(title)”?", isPresented: $confirmingDelete, titleVisibility: .visible) {
                    Button("Delete", role: .destructive) {
                        do {
                            try report.source.delete()
                            dismiss()
                        } catch {
                            ErrorAlert.shared.report(String(localized: "Couldn’t Delete the Report"), error: error)
                        }
                    }
                }
            }
        }
        .sheet(item: $shareSheet) { sheet in
            sheet.onDisappear { try? FileManager.default.removeItem(at: sheet.url.deletingLastPathComponent()) }
        }
        .onAppear {
            guard !report.source.isRead else { return }
            do {
                try report.source.markRead()
            } catch {
                ErrorAlert.shared.report(String(localized: "Couldn’t Mark as Read"), error: error)
            }
        }
    }

    private func displayName(for name: String) -> String {
        switch name {
        case "metadata.json": String(localized: "Metadata")
        case "authorizations.json": String(localized: "Authorizations")
        case "go.log": String(localized: "Go Crash Log")
        case "native.log": String(localized: "Crash Report")
        default: name
        }
    }

    private func share() async {
        isPreparingShare = true
        defer { isPreparingShare = false }
        do {
            shareSheet = CrashReportShareSheet(url: try await report.archive())
        } catch {
            ErrorAlert.shared.report(String(localized: "Couldn’t Share the Report"), error: error)
        }
    }
}

private struct CrashReportFileView: View {
    private enum Contents {
        case metadata([(key: String, value: String)])
        case log(String)
    }

    let report: CrashReportEntry
    let index: Int
    let title: String

    @Environment(\.dismiss) private var dismiss
    @State private var contents: Contents?

    var body: some View {
        Group {
            switch contents {
            case .metadata(let fields):
                Form {
                    ForEach(fields, id: \.key) { field in
                        LabeledContent {
                            Text(verbatim: field.value)
                                .multilineTextAlignment(.trailing)
                                .textSelection(.enabled)
                        } label: {
                            Text(verbatim: field.key)
                        }
                    }
                }
            case .log(let text):
                ScrollView {
                    Text(verbatim: text)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                }
            case nil:
                ProgressView()
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .task {
            guard contents == nil else { return }
            do {
                let text = try await Task.detached(priority: .userInitiated) { [report, index] in
                    try report.source.readText(Int32(index))
                }.value
                if report.files[index].name == "metadata.json" {
                    let fields = try JSONDecoder().decode([String: String].self, from: Data(text.utf8))
                    let keys = ["appVersion", "systemVersion", "os", "arch", "goVersion", "startedAt", "crashedAt"]
                    let otherKeys = fields.keys.filter { !keys.contains($0) }.sorted()
                    contents = .metadata((keys + otherKeys).compactMap { key in
                        guard let value = fields[key], !value.isEmpty else { return nil }
                        return (key, value)
                    })
                } else {
                    contents = .log(text)
                }
            } catch {
                ErrorAlert.shared.report(AlertState(String(localized: "Couldn’t Read the File"), error: error, onDismiss: { dismiss() }))
            }
        }
    }
}

private struct CrashReportShareSheet: UIViewControllerRepresentable, Identifiable {
    let url: URL
    var id: URL { url }

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [url], applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
