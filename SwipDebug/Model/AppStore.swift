import Foundation
import GRDB
import LibSwipDebug
import Observation
import os

@Observable
final class AppStore {
    static let shared = AppStore()

    nonisolated private static let connectionLimit = 100

    private(set) var apps: [AppHistory] = []

    @ObservationIgnored private var observation: AnyDatabaseCancellable?

    private init() {
        Self.write("close the connections of the last run") {
            try $0.execute(sql: "UPDATE connections SET isOpen = FALSE WHERE isOpen")
        }
        observation = ValueObservation.tracking(AppHistory.all.fetchAll).start(in: AppDatabase.shared, scheduling: .immediate) { error in
            AppDirectory.logger.error("read the apps: \(error, privacy: .public)")
        } onChange: { [weak self] in
            self?.apps = $0
        }
    }

    func setAllowed(_ app: AuthorizedApp, _ isAllowed: Bool) throws {
        try AppDatabase.shared.write {
            try $0.execute(sql: "UPDATE apps SET isAllowed = ? WHERE bundleID = ?", arguments: [isAllowed, app.bundleID])
        }
    }

    func delete(_ app: AuthorizedApp) throws {
        _ = try AppDatabase.shared.write(app.delete)
    }

    nonisolated static func save(_ app: AuthorizedApp) throws {
        try AppDatabase.shared.write { try app.save($0) }
    }

    nonisolated static func connected(_ id: String, bundleID: String) {
        write("save a connection of \(bundleID)") {
            try AppConnection(id: id, bundleID: bundleID, startedAt: .now, isOpen: true, services: []).insert($0)
            try $0.execute(
                sql: """
                    DELETE FROM connections WHERE bundleID = :bundleID AND id NOT IN (
                        SELECT id FROM connections WHERE bundleID = :bundleID ORDER BY startedAt DESC LIMIT :limit
                    )
                    """,
                arguments: ["bundleID": bundleID, "limit": connectionLimit])
        }
    }

    nonisolated static func connection(_ id: String, used service: String) {
        write("save a service of a connection") {
            guard var connection = try AppConnection.fetchOne($0, key: id) else { return }
            connection.services.append(service)
            try connection.update($0)
        }
    }

    nonisolated static func disconnected(_ id: String) {
        write("save the end of a connection") {
            try $0.execute(sql: "UPDATE connections SET endedAt = ?, isOpen = FALSE WHERE id = ?", arguments: [Date.now, id])
        }
    }

    nonisolated private static func write(_ action: String, _ updates: (Database) throws -> Void) {
        do {
            try AppDatabase.shared.write(updates)
        } catch {
            AppDirectory.logger.error("\(action, privacy: .public): \(error, privacy: .public)")
        }
    }
}
