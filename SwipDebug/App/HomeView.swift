import Foundation
import SwiftUI

private enum HomeTab: Hashable {
    case apps
    case settings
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
    @State private var wasBackgrounded = false
    @Environment(\.scenePhase) private var scenePhase

    private let server = DebugServer.shared

    var body: some View {
        let isReady = UnsandboxedPlatform.hasRemotedAccess || PairingStore.shared.isPaired
        let isShowingSetup = isReady && server.device.isChecked && server.device.needsSetup && !isSetupDismissed
        Group {
            if !isReady {
                PairingSetupView()
            } else if !server.device.isChecked {
                ProgressView()
            } else {
                tabs
                    .sheet(isPresented: Binding(
                        get: { server.device.needsSetup && !isSetupDismissed },
                        set: { if !$0 { isSetupDismissed = true } }
                    )) {
                        NavigationStack {
                            LoopbackSetupView()
                                .toolbar {
                                    ToolbarItem(placement: .cancellationAction) {
                                        Button("Close", systemImage: "xmark") { isSetupDismissed = true }
                                    }
                                }
                        }
                        .errorAlert()
                    }
            }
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
        .errorAlert(isActive: !isShowingSetup)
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
                        SettingsView()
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
                    SettingsView()
                }
                .tabItem { Label("Settings", systemImage: "gearshape") }
                .tag(HomeTab.settings)
            }
        }
    }
}
