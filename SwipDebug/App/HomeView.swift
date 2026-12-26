import SwiftUI

private enum HomeTab: Hashable {
    case apps
    case settings
}

struct HomeView: View {
    @State private var selection: HomeTab = .apps
    @State private var isSetupDismissed = false
    @Environment(\.scenePhase) private var scenePhase

    private let server = DebugServer.shared
    private let pairing = PairingStore.shared

    var body: some View {
        let isShowingSetup = pairing.isPaired && server.device.isChecked && server.device.needsSetup && !isSetupDismissed
        Group {
            if !pairing.isPaired {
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
        .onChange(of: scenePhase, initial: true) { server.scenePhaseChanged(scenePhase) }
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
