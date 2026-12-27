import SwiftUI

struct PlatformUnsupportedView: View {
    var body: some View {
        ContentUnavailableView {
            Label("Not Available on Mac", systemImage: "desktopcomputer")
        } description: {
            Text("Use SwipDebug on an iPhone or iPad.")
        }
    }
}
