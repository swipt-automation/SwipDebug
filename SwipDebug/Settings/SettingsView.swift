import SwiftUI

struct SettingsView: View {
    private static let sourceCode = URL(string: "https://github.com/swipt-automation/SwipDebug")!

    @State private var confirmingUnpair = false

    var body: some View {
        Form {
            Section {
                NavigationLink {
                    AppSettingsView()
                } label: {
                    Label("App", systemImage: "app")
                }
                if !UnsandboxedPlatform.isActive {
                    NavigationLink {
                        BackgroundView()
                    } label: {
                        Label("Background Service", systemImage: "arrow.clockwise.circle")
                    }
                }
            }
            if !UnsandboxedPlatform.hasRemotedAccess {
                Section("Pairing") {
                    NavigationLink {
                        PairingSetupView(isStandalone: false)
                    } label: {
                        Label("Pair Again", systemImage: "link")
                    }
                    Button(role: .destructive) {
                        confirmingUnpair = true
                    } label: {
                        Label {
                            Text("Unpair")
                        } icon: {
                            Image(systemName: "trash")
                                .foregroundStyle(.red)
                        }
                    }
                    .confirmationDialog("Unpair?", isPresented: $confirmingUnpair, titleVisibility: .visible) {
                        Button("Unpair", role: .destructive) {
                            PairingStore.shared.clear()
                        }
                    }
                }
            }
            Section("Debug") {
                CrashReportLink()
            }
            Section("About") {
                Link(destination: Self.sourceCode) {
                    Label("Source Code", systemImage: "chevron.left.forwardslash.chevron.right")
                }
            }
        }
        .navigationTitle("Settings")
    }
}

private struct AppSettingsView: View {
    @State private var language = AppLanguage.selected
    @State private var isRestartRequired = false

    var body: some View {
        Form {
            Picker(selection: $language) {
                Text(verbatim: AppLanguage.systemDefaultName(in: language)).tag(String?.none)
                ForEach(AppLanguage.available, id: \.self) { code in
                    Text(verbatim: AppLanguage.name(of: code)).tag(String?.some(code))
                }
            } label: {
                Label("Language", systemImage: "globe")
            }
            .onChange(of: language) {
                AppLanguage.select(language)
                isRestartRequired = true
            }
        }
        .navigationTitle("App")
        .navigationBarTitleDisplayMode(.inline)
        .alert("Restart Required", isPresented: $isRestartRequired) {
            Button("OK", role: .cancel) {}
        } message: {
            Text("The new language takes effect after you restart the app.")
        }
    }
}
