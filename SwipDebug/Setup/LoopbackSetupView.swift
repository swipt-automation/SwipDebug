import Foundation
import SwiftUI
import UIKit

struct LoopbackSetupView: View {
    private static let localDevVPN = URL(string: "localdevvpn://")!
    private static let localDevVPNStore = URL(string: "https://apps.apple.com/app/id6755608044")!

    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @State private var hasLocalDevVPN = false

    private let device = DebugServer.shared.device

    var body: some View {
        Group {
            if let problem = device.problem {
                problemView(problem)
            } else if device.isCellularUnsupported {
                SetupPage(
                    "antenna.radiowaves.left.and.right.slash", Text("Unsupported Network"),
                    description: Text(verbatim: DeviceConnection.cellularUnavailableMessage)
                ) {
                } actions: {
                }
            } else {
                SetupPage(
                    "network", Text("Loopback VPN"),
                    description: Text("SwipDebug needs a loopback VPN to connect to developer services.")
                ) {
                } actions: {
                    localDevVPNButton
                    SetupSecondaryButton(title: Text("More Options…")) { openURL(.setupGuide) }
                }
            }
        }
        .onChange(of: scenePhase == .active, initial: true) {
            hasLocalDevVPN = UIApplication.shared.canOpenURL(Self.localDevVPN)
        }
    }

    @ViewBuilder
    private var localDevVPNButton: some View {
        if hasLocalDevVPN {
            SetupPrimaryButton(title: Text("Open LocalDevVPN")) { openURL(Self.localDevVPN) }
        } else {
            SetupPrimaryButton(title: Text("Get LocalDevVPN")) { openURL(Self.localDevVPNStore) }
        }
    }

    @ViewBuilder
    private func problemView(_ problem: DeviceProblem) -> some View {
        switch problem.kind {
        case .developerModeOff:
            SetupPage(
                "hammer", Text(verbatim: problem.title),
                description: Text(verbatim: problem.unavailableReason)
            ) {
            } actions: {
                SetupPrimaryButton(title: Text("Open Settings"), action: openSettings)
                SetupSecondaryButton(title: Text("Retry")) { device.retry() }
            }
        case .loopbackAddress:
            SetupPage(
                "network.slash", Text(verbatim: problem.title),
                description: Text(verbatim: problem.unavailableReason)
            ) {
            } actions: {
                localDevVPNButton
                SetupSecondaryButton(title: Text("Retry")) { device.retry() }
            }
        case .noDiskImage, .diskImage, .unsupported, .other:
            SetupPage(
                icon(for: problem.kind), Text(verbatim: problem.title),
                description: Text(verbatim: problem.message)
            ) {
            } actions: {
                SetupPrimaryButton(title: Text("Retry")) { device.retry() }
                if !problem.message.isEmpty {
                    SetupSecondaryButton(title: Text("Copy")) {
                        UIPasteboard.general.string = "\(problem.title)\n\(problem.message)"
                    }
                }
            }
        }
    }

    private func icon(for kind: DeviceProblem.Kind) -> String {
        switch kind {
        case .noDiskImage, .diskImage:
            "externaldrive.badge.exclamationmark"
        case .unsupported:
            UIDevice.isPad ? "ipad.badge.exclamationmark" : "iphone.badge.exclamationmark"
        default:
            "exclamationmark.triangle"
        }
    }

    private func openSettings() {
        Task {
            if await UIApplication.shared.open(URL(string: "App-Prefs:")!) { return }
            await UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!)
        }
    }
}

extension URL {
    static var setupGuide: URL {
        URL(string: "https://swipt.io/\(Bundle.main.preferredLocalizations.first ?? "en")/docs/setup")!
    }
}
