import SwiftUI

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
                let days = history.days
                if days.isEmpty {
                    Section {
                        Text("Not used yet")
                            .foregroundStyle(.secondary)
                    }
                }
                ForEach(days, id: \.date) { day in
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
        LabeledContent {
            Text(connection.startedAt, format: .dateTime.hour().minute())
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(connection.services, id: \.self) { service in
                    Text(verbatim: service)
                        .font(.footnote.monospaced())
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.quaternary, in: .rect(cornerRadius: 6))
                }
            }
        }
    }
}
