import SwiftUI
import UIKit

struct DirectPairingPromptView: View {
    let onDismiss: () -> Void

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @State private var path: [PairingRoute] = []

    var body: some View {
        NavigationStack(path: $path) {
            SetupPage(
                UIDevice.isPad ? "macbook.and.ipad" : "macbook.and.iphone", Text("Switch to Local Pairing"),
                description: Text("After a one-time setup with a Mac, you can use LDProbe’s direct connection without a Loopback VPN.")
            ) {
            } actions: {
                SetupPrimaryButton(title: Text("Connect to Mac")) { path.append(.mac(nil)) }
                SetupSecondaryButton(title: Text("Not Now"), action: onDismiss)
            }
            .toolbar(.hidden, for: .navigationBar)
            .pairingDestinations(path: $path)
        }
        .presentationDetents(path.isEmpty && dynamicTypeSize <= .xLarge ? [.medium] : [.large])
        .presentationBackground(.background)
        .onChange(of: PairingStore.shared.revision) { onDismiss() }
        .errorAlert()
    }
}
