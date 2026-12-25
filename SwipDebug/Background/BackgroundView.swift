import SwiftUI

struct BackgroundView: View {
    @Bindable private var settings = BackgroundSettings.shared

    var body: some View {
        Form {
            Section {
                Toggle("Enabled", isOn: $settings.isEnabled)
            } footer: {
                Text("SwipDebug needs to stay running in the background so that other apps can use it.")
            }
            if settings.isEnabled, !UnsandboxedPlatform.isActive {
                Section("Keep Running With") {
                    Picker("Keep Running With", selection: $settings.mode) {
                        option("Developer Service", description: "Requires iOS 27.2.")
                            .selectionDisabled(!BackgroundAssertion.isSupported)
                            .tag(BackgroundMode.system)
                        option("Location Service", description: "Doesn’t actually determine your location.")
                            .tag(BackgroundMode.location)
                    }
                    .pickerStyle(.inline)
                    .labelsHidden()
                }
            }
        }
        .navigationTitle("Background Service")
    }

    private func option(_ title: LocalizedStringKey, description: LocalizedStringKey) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
            Text(description)
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
    }
}
