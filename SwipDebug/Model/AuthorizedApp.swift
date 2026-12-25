import Foundation
import GRDB

nonisolated struct AuthorizedApp: Codable, FetchableRecord, PersistableRecord {
    static let databaseTableName = "apps"
    static let connections = hasMany(AppConnection.self)

    var bundleID: String
    var name: String
    var icon: Data
    var isAllowed: Bool
    var identity: String
    var key: Data
    var authorizedAt: Date
}

nonisolated struct AppConnection: Codable, Identifiable, FetchableRecord, PersistableRecord {
    static let databaseTableName = "connections"

    var id: String
    var bundleID: String
    var startedAt: Date
    var endedAt: Date?
    var isOpen: Bool
    var services: [String]
}

nonisolated struct AppHistory: Decodable, Identifiable, FetchableRecord {
    static let all =
        AuthorizedApp
        .including(all: AuthorizedApp.connections.order(Column("startedAt").desc))
        .order(Column("authorizedAt").desc)
        .asRequest(of: AppHistory.self)

    var app: AuthorizedApp
    var connections: [AppConnection]

    var id: String { app.bundleID }

    var days: [(date: Date, connections: [AppConnection])] {
        Dictionary(grouping: connections.filter { !$0.services.isEmpty }) { Calendar.current.startOfDay(for: $0.startedAt) }
            .map { (date: $0.key, connections: $0.value) }
            .sorted { $0.date > $1.date }
    }
}
