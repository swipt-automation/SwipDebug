import SwiftUI

struct AppView: View {
    let id: String

    @State private var isRevoking = false
    @Environment(\.dismiss) private var dismiss

    private let store = AppStore.shared

    var body: some View {
        let history = store.apps.first { $0.id == id }
        Form {
            if let history {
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
                Section("Actions") {
                    Button("Revoke Access", role: .destructive) { isRevoking = true }
                        .alert("Revoke Access for “\(history.app.name)”?", isPresented: $isRevoking) {
                            Button("Cancel", role: .cancel) {}
                            Button("Revoke", role: .destructive) { DebugServer.shared.revoke(history.app) }
                        }
                }
            }
        }
        .navigationTitle(history?.app.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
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
        VStack(alignment: .leading, spacing: 4) {
            ForEach(connection.services, id: \.self) { service in
                Text(verbatim: service)
            }
            Text(verbatim: [time, duration].compactMap(\.self).joined(separator: " · "))
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
    }

    private var time: String {
        connection.startedAt.formatted(date: .omitted, time: .shortened)
    }

    private var duration: String? {
        if connection.isOpen {
            return String(localized: "In Use")
        }
        guard let endedAt = connection.endedAt else { return nil }
        return Duration.seconds(max(1, endedAt.timeIntervalSince(connection.startedAt)))
            .formatted(.units(allowed: [.hours, .minutes, .seconds], width: .abbreviated, maximumUnitCount: 2))
    }
}
