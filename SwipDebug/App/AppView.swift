import SwiftUI
import UIKit

struct AppView: View {
    let id: String

    @Environment(\.dismiss) private var dismiss

    private let store = AppStore.shared

    var body: some View {
        let history = store.apps.first { $0.id == id }
        Form {
            if let history {
                Section {
                    Toggle(
                        "Allow Access",
                        isOn: Binding {
                            history.app.isAllowed
                        } set: {
                            DebugServer.shared.setAllowed(history.app, $0)
                        })
                }
                ForEach(history.days, id: \.date) { day in
                    DaySection(date: day.date, connections: day.connections)
                }
            }
        }
        .navigationTitle(history?.app.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let history {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button(role: .destructive) {
                            DebugServer.shared.delete(history.app)
                        } label: {
                            Label("Delete Record", systemImage: "trash")
                        }
                    } label: {
                        Label("Others", systemImage: "ellipsis")
                    }
                }
            }
        }
        .onChange(of: history == nil) { dismiss() }
    }
}

private struct DaySection: View {
    private static let dateFormatter = {
        let formatter = DateFormatter()
        formatter.dateStyle = .medium
        formatter.timeStyle = .none
        formatter.doesRelativeDateFormatting = true
        return formatter
    }()

    let date: Date
    let connections: [AppConnection]

    @State private var isExpanded = true

    var body: some View {
        Section(isExpanded: $isExpanded) {
            ForEach(connections, content: ConnectionRow.init)
        } header: {
            Button {
                withAnimation { isExpanded.toggle() }
            } label: {
                HStack {
                    Text(verbatim: Self.dateFormatter.string(from: date))
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tint)
                        .rotationEffect(.degrees(isExpanded ? 90 : 0))
                        .accessibilityHidden(true)
                }
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityValue(isExpanded ? Text("Expanded") : Text("Collapsed"))
        }
    }
}

private struct ConnectionRow: View {
    let connection: AppConnection

    var body: some View {
        HStack {
            ServiceNames(services: connection.services)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(connection.startedAt, format: .dateTime.hour().minute())
                .foregroundStyle(.secondary)
                .fixedSize()
        }
        .alignmentGuide(.listRowSeparatorLeading) { _ in 0 }
    }
}

private struct ServiceNames: UIViewRepresentable {
    let services: [String]
    @ScaledMetric(relativeTo: .footnote) private var fontSize: CGFloat = 13

    func makeUIView(context: Context) -> UITextView {
        let storage = NSTextStorage()
        let layout = ServiceLayoutManager()
        let container = NSTextContainer(size: .zero)
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let view = ServiceTextView(frame: .zero, textContainer: container)
        view.textContainerInset = UIEdgeInsets(top: 2, left: 6, bottom: 2, right: 6)
        view.backgroundColor = .clear
        view.isEditable = false
        view.isSelectable = true
        view.isScrollEnabled = false
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        let text = services.joined(separator: "\n")
        guard view.text != text || view.font?.pointSize != fontSize else { return }
        let paragraph = NSMutableParagraphStyle()
        paragraph.paragraphSpacing = 8
        paragraph.lineBreakMode = .byCharWrapping
        let selection = view.selectedRange
        view.attributedText = NSAttributedString(
            string: text,
            attributes: [
                .font: UIFont.monospacedSystemFont(ofSize: fontSize, weight: .regular),
                .foregroundColor: UIColor.label,
                .paragraphStyle: paragraph,
            ])
        if view.isFirstResponder {
            view.selectedRange = selection
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UITextView, context: Context) -> CGSize? {
        guard let width = proposal.width else { return nil }
        let size = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude))
        return CGSize(width: width, height: ceil(size.height))
    }
}

private final class ServiceTextView: UITextView {
    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        if action == #selector(selectAll(_:)) {
            return selectedRange.length < textStorage.length
        }
        return super.canPerformAction(action, withSender: sender)
    }
}

private final nonisolated class ServiceLayoutManager: NSLayoutManager {
    override func drawBackground(forGlyphRange glyphsToShow: NSRange, at origin: CGPoint) {
        if let text = textStorage?.string as NSString?, let container = textContainers.first {
            let visible = characterRange(forGlyphRange: glyphsToShow, actualGlyphRange: nil)
            UIColor.quaternaryLabel.setFill()
            text.enumerateSubstrings(in: text.paragraphRange(for: visible), options: [.byParagraphs, .substringNotRequired]) { _, range, _, _ in
                let glyphs = self.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
                let bounds = self.boundingRect(forGlyphRange: glyphs, in: container)
                let rect = bounds.offsetBy(dx: origin.x, dy: origin.y).insetBy(dx: -6, dy: -2)
                UIBezierPath(roundedRect: rect, cornerRadius: 6).fill()
            }
        }
        super.drawBackground(forGlyphRange: glyphsToShow, at: origin)
    }
}
