import SwiftUI
import UIKit

struct AuthorizedAppLabel: View {
    private static let iconSize: CGFloat = 40

    let app: AuthorizedApp

    var body: some View {
        HStack(spacing: 12) {
            icon
                .frame(width: Self.iconSize, height: Self.iconSize)
                .clipShape(.rect(cornerRadius: Self.iconSize * 0.225, style: .continuous))
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: app.name)
                Text(verbatim: app.bundleID)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            .lineLimit(1)
        }
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder
    private var icon: some View {
        if let image = UIImage(data: app.icon) {
            Image(uiImage: image)
                .resizable()
                .scaledToFill()
        } else {
            Image(systemName: "app.dashed")
                .resizable()
                .scaledToFit()
                .foregroundStyle(.secondary)
        }
    }
}
