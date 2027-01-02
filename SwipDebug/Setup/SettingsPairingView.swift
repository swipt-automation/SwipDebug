import SwiftUI
import UIKit

@available(iOS 27, *)
struct SettingsPairingView: View {
    private let session = PairingSession.shared

    var body: some View {
        SetupPage(nil, Text("Pair in Settings")) {
            PairingGuideView(hostName: session.hostName)
            VStack(alignment: .leading, spacing: 10) {
                SetupStepLine(number: 1, text: Text("Go to Settings › Privacy & Security › Developer Mode."))
                SetupStepLine(number: 2, text: Text("Tap “\("Pair with \(session.hostName)")”."))
            }
            if session.isInProgress {
                InlineProgress("Waiting for Settings")
            }
        } actions: {
            SetupPrimaryButton(title: Text("Start"), action: pair)
            if session.isInProgress {
                SetupSecondaryButton(title: Text("Cancel")) { session.cancel() }
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .onDisappear {
            if session.isInProgress {
                session.cancel()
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
