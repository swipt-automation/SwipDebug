import Foundation
import SwiftUI

private enum HomeTab: Hashable {
    case apps
    case settings
}

private enum HomeSheet: Identifiable {
    case loopback
    case pairing
    case directPairing

    var id: Self { self }
}

struct HomeView: View {
    var body: some View {
        if ProcessInfo.processInfo.isiOSAppOnMac {
            PlatformUnsupportedView()
        } else {
            SupportedHomeView()
        }
    }
}

private struct SupportedHomeView: View {
    @State private var selection: HomeTab = .apps
    @State private var isSetupDismissed = false
    @State private var pairingSheet: HomeSheet?
    @State private var isCheckingPairing = true
    @State private var wasBackgrounded = false
    @Environment(\.scenePhase) private var scenePhase

    private let server = DebugServer.shared

    var body: some View {
        let isReady = UnsandboxedPlatform.hasRemotedAccess || PairingStore.shared.isPaired
        let activeSheet: HomeSheet? = pairingSheet ?? (server.device.needsSetup && !isSetupDismissed ? .loopback : nil)
        let isShowingModal = isReady && server.device.isChecked && activeSheet != nil
        Group {
            if !isReady {
                PairingSetupView()
            } else if isCheckingPairing || !server.device.isChecked {
                ProgressView()
            } else {
                tabs
                    .sheet(item: Binding(
                        get: { activeSheet },
                        set: { newValue in
                            guard newValue == nil else { return }
                            switch activeSheet {
                            case .pairing, .directPairing:
                                dismissPairing()
                            case .loopback:
                                isSetupDismissed = true
                            case nil:
                                break
                            }
                        }
                    )) { sheet in
                        switch sheet {
                        case .loopback:
                            NavigationStack {
                                LoopbackSetupView()
                                    .toolbar {
                                        ToolbarItem(placement: .cancellationAction) {
                                            Button("Close", systemImage: "xmark") { isSetupDismissed = true }
                                        }
                                    }
                            }
                            .errorAlert()
                        case .pairing:
                            PairingSetupView(onComplete: dismissPairing)
                        case .directPairing:
                            DirectPairingPromptView(onDismiss: dismissPairing)
                                .onAppear { PairingStore.shared.markDirectPairingSuggested() }
                        }
                    }
            }
        }
        .task(id: server.device.isChecked) {
            guard isCheckingPairing, server.device.isChecked else { return }
            let shouldSuggest = await PairingStore.shared.shouldSuggestDirectPairing(isDirect: server.device.isDirect)
            guard !Task.isCancelled else { return }
            if shouldSuggest {
                pairingSheet = .directPairing
            }
            isCheckingPairing = false
        }
        .onChange(of: isReady) {
            if !isReady { pairingSheet = nil }
        }
        .onChange(of: server.device.needsSetup) {
            if !server.device.needsSetup {
                isSetupDismissed = false
            }
        }
        .onChange(of: server.device.problem) {
            if server.device.problem != nil {
                isSetupDismissed = false
            }
        }
        .onChange(of: scenePhase, initial: true) { _, newPhase in
            if newPhase == .background {
                wasBackgrounded = true
            } else if newPhase == .active, wasBackgrounded {
                wasBackgrounded = false
                isSetupDismissed = false
            }
            server.scenePhaseChanged(newPhase)
        }
        .errorAlert(isActive: isReady && !isShowingModal)
    }

    private func dismissPairing() {
        if pairingSheet == .directPairing, server.device.needsSetup, server.device.problem == nil, !server.device.isCellularUnsupported {
            isSetupDismissed = true
        }
        pairingSheet = nil
    }

    @ViewBuilder
    private var tabs: some View {
        if #available(iOS 18, *) {
            TabView(selection: $selection) {
                Tab("Authorizations", systemImage: "app.badge.checkmark", value: HomeTab.apps) {
                    NavigationStack {
                        AppsView()
                    }
                }
                Tab("Settings", systemImage: "gearshape", value: HomeTab.settings) {
                    NavigationStack {
                        SettingsView { pairingSheet = .pairing }
                    }
                }
            }
            .tabViewStyle(.sidebarAdaptable)
        } else {
            TabView(selection: $selection) {
                NavigationStack {
                    AppsView()
                }
                .tabItem { Label("Authorizations", systemImage: "app.badge.checkmark") }
                .tag(HomeTab.apps)
                NavigationStack {
                    SettingsView { pairingSheet = .pairing }
                }
                .tabItem { Label("Settings", systemImage: "gearshape") }
                .tag(HomeTab.settings)
            }
        }
    }
}
