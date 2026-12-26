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

    nonisolated static func recordService(_ id: String, bundleID: String, service: String) {
        write("save a service of \(bundleID)") {
            if var connection = try AppConnection.fetchOne($0, key: id) {
                connection.services.append(service)
                try connection.update($0)
            } else {
                try AppConnection(id: id, bundleID: bundleID, startedAt: .now, services: [service]).insert($0)
                try $0.execute(
                    sql: """
                        DELETE FROM connections WHERE bundleID = :bundleID AND id NOT IN (
                            SELECT id FROM connections WHERE bundleID = :bundleID ORDER BY startedAt DESC LIMIT :limit
                        )
                        """,
                    arguments: ["bundleID": bundleID, "limit": connectionLimit])
            }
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
