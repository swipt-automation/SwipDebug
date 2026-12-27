import LibSwipDebug
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct PairingSetupView: View {
    var isStandalone = true

    @Environment(\.dismiss) private var dismiss
    @State private var isPickingFile = false
    @State private var hasCrashReports = false

    private let pairing = PairingStore.shared

    var body: some View {
        if isStandalone {
            NavigationStack {
                content
                    .toolbar {
                        if hasCrashReports {
                            ToolbarItem(placement: .topBarTrailing) {
                                NavigationLink {
                                    CrashReportListView()
                                } label: {
                                    Label("Crash Report", systemImage: "ladybug.fill")
                                }
                            }
                        }
                    }
                    .task {
                        hasCrashReports = await Task.detached(priority: .utility) {
                            (try? listCrashReports().isEmpty) == false
                        }.value
                    }
            }
        } else {
            content
                .toolbar(.hidden, for: .tabBar)
                .onChange(of: pairing.revision) {
                    if pairing.isPaired {
                        dismiss()
                    }
                }
        }
    }

    private var content: some View {
        Group {
            if #available(iOS 27, *) {
                SettingsPairingView(isPickingFile: $isPickingFile)
            } else {
                FilePairingView(isPickingFile: $isPickingFile)
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .fileImporter(isPresented: $isPickingFile, allowedContentTypes: [.item]) { result in
            if case .success(let url) = result {
                importFile(url)
            }
        }
        .onDisappear {
            if #available(iOS 27, *) {
                PairingSession.shared.cancel()
            }
        }
    }

    private func importFile(_ url: URL) {
        Task {
            do {
                try PairingStore.shared.save(parsePairingRecord(await url.pickedFileContents())!)
            } catch {
                ErrorAlert.shared.report(String(localized: "Couldn’t Import the Pairing File"), error: error)
            }
        }
    }
}

@available(iOS 27, *)
private struct SettingsPairingView: View {
    @Binding var isPickingFile: Bool

    private let session = PairingSession.shared

    var body: some View {
        SetupPage(
            "link", Text("Pair with This Device"),
            description: Text("SwipDebug needs to pair with this device to connect to its developer services.")
        ) {
            PairingGuideView(hostName: session.hostName)
            VStack(alignment: .leading, spacing: 10) {
                SetupStepLine(number: 1, text: Text("Go to Settings › Privacy & Security › Developer Mode."))
                SetupStepLine(number: 2, text: Text("Tap “\("Pair with \(session.hostName)")”."))
            }
            if session.isInProgress {
                InlineProgress("Waiting for Settings")
            }
        } actions: {
            SetupPrimaryButton(title: Text("Pair in Settings"), action: pair)
            if session.isInProgress {
                SetupSecondaryButton(title: Text("Cancel")) { session.cancel() }
            } else {
                SetupSecondaryButton(title: Text("Import Pairing File…")) { isPickingFile = true }
            }
        }
    }

    private func pair() {
        session.start()
        guard session.isInProgress else { return }
        Task {
            if await UIApplication.shared.open(URL(string: "App-Prefs:")!) { return }
            await UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!)
        }
    }
}

private struct FilePairingView: View {
    @Binding var isPickingFile: Bool
    @Environment(\.openURL) private var openURL

    var body: some View {
        SetupPage(
            "link", Text("Pair with This Device"),
            description: Text(
                "SwipDebug needs to pair with this device to connect to its developer services.\n\nOn devices running a version earlier than iOS 27, SwipDebug can’t provide self-service pairing, so you need a computer to get a pairing file.")
        ) {
        } actions: {
            SetupPrimaryButton(title: Text("Import Pairing File…")) { isPickingFile = true }
            SetupSecondaryButton(title: Text("How to Get This File")) { openURL(.setupGuide) }
        }
    }
}
