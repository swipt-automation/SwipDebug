import Foundation
import LibSwipDebug
import SwiftUI

struct LockdownSetupView: View {
    let credentials: MacCredentials?
    let pendingRecord: PendingLockdownRecord?
    let onConnectMac: () -> Void

    @State private var task: Task<Void, Never>?

    private var isWorking: Bool { task != nil }

    var body: some View {
        SetupPage(
            "cable.connector",
            Text("Enable Direct Connection"),
            description: Text(
                "SwipDebug needs a one-time setup over USB so it can connect without a loopback VPN.\n\nConnect this device to a Mac with a USB cable and unlock it.")
        ) {
            if isWorking {
                InlineProgress("Setting Up…")
            }
        } actions: {
            if credentials != nil {
                SetupPrimaryButton(title: Text("Continue"), action: runUSBSetup)
                    .disabled(isWorking)
                if isWorking {
                    SetupSecondaryButton(title: Text("Cancel")) {
                        task?.cancel()
                        task = nil
                    }
                }
            } else {
                SetupPrimaryButton(title: Text("Connect to Mac"), action: onConnectMac)
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .interactiveDismissDisabled(isWorking)
        .task {
            guard credentials == nil, let pendingRecord else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(2))
                guard !Task.isCancelled else { return }
                if (try? await probeLocalLockdown()) == true {
                    try? PairingStore.shared.save(pendingRecord.record)
                    return
                }
            }
        }
        .onDisappear {
            task?.cancel()
            task = nil
        }
    }

    private func runUSBSetup() {
        guard let credentials, !isWorking else { return }
        task = Task {
            defer { task = nil }
            do {
                let deviceUDID = pendingRecord?.record.deviceUDID() ?? PairingStore.shared.record?.deviceUDID() ?? ""
                let recordData = pendingRecord?.record.encoded() ?? Data()
                let data = try await enableMacUSBPairing(
                    credentials.host, credentials.port, credentials.username, credentials.password,
                    deviceUDID, recordData
                )
                guard !Task.isCancelled, let record = try parsePairingRecord(data) else { return }
                try PairingStore.shared.save(record)
            } catch is CancellationError {
            } catch {
                ErrorAlert.shared.report(String(localized: "Couldn’t Enable Direct Connection"), error: error)
            }
        }
    }
}
