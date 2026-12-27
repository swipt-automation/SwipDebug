import SwiftUI

struct BackgroundView: View {
    @Bindable private var background = DebugServer.shared.background

    var body: some View {
        Form {
            Section("Keep Running With") {
                Picker("Keep Running With", selection: $background.mode) {
                    option("Developer Service", description: "Requires iOS 27.2.")
                        .selectionDisabled(!BackgroundAssertion.isSupported)
                        .tag(BackgroundService.Mode.system)
                    option("Location Service", description: "Doesn’t actually determine your location.")
                        .tag(BackgroundService.Mode.location)
                }
                .pickerStyle(.inline)
                .labelsHidden()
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
