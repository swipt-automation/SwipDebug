import Foundation
import LibSwipDebug
import SwiftUI
import UniformTypeIdentifiers

struct MacCredentials: Hashable {
    let host: String
    let port: UInt16
    let username: String
    let password: String
}

struct PendingLockdownRecord: Hashable {
    let id = UUID()
    let record: PairingRecord

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.id == rhs.id
    }

    func hash(into hasher: inout Hasher) {
        hasher.combine(id)
    }
}

enum PairingRoute: Hashable {
    case mac(PendingLockdownRecord?)
    case settings
    case lockdownSetup(MacCredentials?, PendingLockdownRecord?)
}

struct PairingSetupView: View {
    var onComplete: (() -> Void)?

    @State private var path: [PairingRoute] = []
    @State private var isPickingFile = false
    @State private var fileImportTask: Task<Void, Never>?
    @State private var hasCrashReports = false

    private var isImportingFile: Bool { fileImportTask != nil }

    var body: some View {
        NavigationStack(path: $path) {
            SetupPage(
                "link", Text("Pair with This Device"),
                description: Text("SwipDebug needs to pair with this device to connect to its developer services.")
            ) {
                if #available(iOS 27, *) {
                    VStack(spacing: 12) {
                        PairingOption(
                            "Import from a Mac",
                            description: "Doesn’t require a loopback VPN when in use.",
                            systemImage: "laptopcomputer",
                            route: .mac(nil))
                        PairingOption(
                            "Pair in Settings",
                            description: "Requires a loopback VPN when in use.",
                            systemImage: "gear",
                            route: .settings)
                    }
                    .frame(maxWidth: 480)
                    .padding(.top, 8)
                    .disabled(isImportingFile)
                }
            } actions: {
                if #unavailable(iOS 27) {
                    SetupPrimaryButton(title: Text("Import from a Mac")) { path.append(.mac(nil)) }
                        .disabled(isImportingFile)
                }
                SetupSecondaryButton(title: Text("Import from a File…"), isWorking: isImportingFile) { isPickingFile = true }
                if #unavailable(iOS 27) {
                    Link(destination: .setupGuide) {
                        Text("How to Get This File")
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .contentShape(.rect)
                    }
                }
            }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if let onComplete {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Close", systemImage: "xmark", action: onComplete)
                    }
                } else if hasCrashReports {
                    ToolbarItem(placement: .topBarTrailing) {
                        NavigationLink {
                            CrashReportListView()
                        } label: {
                            Label("Crash Report", systemImage: "ladybug.fill")
                        }
                    }
                }
            }
            .pairingDestinations(path: $path)
        }
        .fileImporter(isPresented: $isPickingFile, allowedContentTypes: [.item]) { result in
            if case .success(let url) = result {
                importFile(url)
            }
        }
        .onChange(of: PairingStore.shared.revision) { onComplete?() }
        .onDisappear { fileImportTask?.cancel() }
        .task {
            guard onComplete == nil else { return }
            hasCrashReports = await Task.detached(priority: .utility) {
                (try? listCrashReports().isEmpty) == false
            }.value
        }
        .errorAlert()
    }

    private func importFile(_ url: URL) {
        fileImportTask = Task {
            defer { fileImportTask = nil }
            do {
                let data = try await url.pickedFileContents()
                try Task.checkCancellation()
                guard let record = try parsePairingRecord(data) else { return }
                if record.isLockdown() {
                    let isReady = try await probeLocalLockdown()
                    guard !Task.isCancelled else { return }
                    if !isReady {
                        path.append(.lockdownSetup(nil, PendingLockdownRecord(record: record)))
                        return
                    }
                }
                try PairingStore.shared.save(record)
            } catch is CancellationError {
            } catch {
                ErrorAlert.shared.report(String(localized: "Couldn’t Import the Pairing File"), error: error)
            }
        }
    }
}

private struct PairingOption: View {
    let title: LocalizedStringKey
    let description: LocalizedStringKey
    let systemImage: String
    let route: PairingRoute

    init(_ title: LocalizedStringKey, description: LocalizedStringKey, systemImage: String, route: PairingRoute) {
        self.title = title
        self.description = description
        self.systemImage = systemImage
        self.route = route
    }

    var body: some View {
        NavigationLink(value: route) {
            HStack(spacing: 14) {
                Image(systemName: systemImage)
                    .font(.title2)
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 36)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.headline)
                    Text(description)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 0)
                Image(systemName: "chevron.forward")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .padding(.horizontal, 4)
            .padding(.vertical, 10)
        }
        .foregroundStyle(.primary)
        .tint(Color(.systemGray2))
        .buttonStyle(.bordered)
        .buttonBorderShape(.roundedRectangle(radius: 26))
    }
}

extension View {
    func pairingDestinations(path: Binding<[PairingRoute]>) -> some View {
        navigationDestination(for: PairingRoute.self) { route in
            switch route {
            case .mac(let pendingRecord):
                MacPairingView(pendingRecord: pendingRecord) { credentials in
                    path.wrappedValue.append(.lockdownSetup(credentials, nil))
                }
            case .settings:
                if #available(iOS 27, *) {
                    SettingsPairingView()
                }
            case .lockdownSetup(let credentials, let pendingRecord):
                LockdownSetupView(credentials: credentials, pendingRecord: pendingRecord) {
                    path.wrappedValue.append(.mac(pendingRecord))
                }
            }
        }
    }
}
