import SwiftUI

private enum HomeTab: Hashable {
    case apps
    case settings
}

struct HomeView: View {
    @State private var selection: HomeTab = .apps
    @Environment(\.scenePhase) private var scenePhase

    private let server = DebugServer.shared
    private let pairing = PairingStore.shared

    var body: some View {
        Group {
            if !pairing.isPaired {
                PairingSetupView()
            } else if server.device.isFound == false {
                LoopbackSetupView()
            } else {
                tabs
            }
        }
        .onChange(of: scenePhase, initial: true) { server.scenePhaseChanged(scenePhase) }
        .onOpenURL(perform: server.open)
        .errorAlert()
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
