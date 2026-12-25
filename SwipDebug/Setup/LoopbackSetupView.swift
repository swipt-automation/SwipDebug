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
        if device.usesCellular == true {
            SetupPage(
                "antenna.radiowaves.left.and.right.slash", Text("Unsupported Network"),
                description: Text("SwipDebug only stops working on cellular data, due to Apple’s restrictions on developer services.")
            ) {
            } actions: {
            }
        } else {
            SetupPage(
                "network", Text("Loopback VPN"),
                description: Text("SwipDebug needs a loopback VPN to connect to developer services.")
            ) {
            } actions: {
                if hasLocalDevVPN {
                    SetupPrimaryButton(title: Text("Open LocalDevVPN")) { openURL(Self.localDevVPN) }
                } else {
                    SetupPrimaryButton(title: Text("Get LocalDevVPN")) { openURL(Self.localDevVPNStore) }
                }
                SetupSecondaryButton(title: Text("More Options…")) { openURL(.setupGuide) }
            }
            .onChange(of: scenePhase == .active, initial: true) {
                hasLocalDevVPN = UIApplication.shared.canOpenURL(Self.localDevVPN)
            }
        }
    }
}

extension URL {
    static var setupGuide: URL {
        URL(string: "https://swipt.io/\(Bundle.main.preferredLocalizations.first ?? "en")/docs/setup")!
    }
}
