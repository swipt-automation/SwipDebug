import Foundation
import GRDB
import os

nonisolated enum AppDatabase {
    private static let url = AppDirectory.support.appending(path: "SwipDebug.sqlite")

    static let shared = open()

    static func authorizationSnapshot() throws -> Data? {
        struct Authorization: Codable, FetchableRecord {
            struct Connection: Codable, FetchableRecord {
                let startedAt: Date
                let services: [String]
            }

            let bundleID: String
            let name: String
            let isAllowed: Bool
            let authorizedAt: Date
            let connections: [Connection]
        }

        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        var configuration = Configuration()
        configuration.readonly = true
        let database = try DatabaseQueue(path: url.path, configuration: configuration)
        let records = try database.read { db in
            try AppHistory.all
                .select(Column("bundleID"), Column("name"), Column("isAllowed"), Column("authorizedAt"))
                .asRequest(of: Authorization.self)
                .fetchAll(db)
        }
        guard !records.isEmpty else { return nil }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        return try encoder.encode(records)
    }

    private static func open() -> DatabaseQueue {
        do {
            do {
                return try load()
            } catch let error as DatabaseError where error.resultCode == .SQLITE_CORRUPT || error.resultCode == .SQLITE_NOTADB {
                AppDirectory.logger.error("reset \(url.lastPathComponent, privacy: .public): \(error, privacy: .public)")
                try remove()
                return try load()
            }
        } catch {
            fatalError("cannot open \(url.lastPathComponent): \(error)")
        }
    }

    private static func load() throws -> DatabaseQueue {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        var database = try DatabaseQueue(path: url.path)
        if try database.read(migrator.hasBeenSuperseded) {
            AppDirectory.logger.error("reset the data of a newer SwipDebug")
            try database.close()
            try remove()
            try AppDirectory.reset()
            database = try DatabaseQueue(path: url.path)
        }
        try migrator.migrate(database)
        return database
    }

    private static func remove() throws {
        for path in [url.path, url.path + "-journal", url.path + "-wal", url.path + "-shm"] where FileManager.default.fileExists(atPath: path) {
            try FileManager.default.removeItem(atPath: path)
        }
    }

    private static let migrator: DatabaseMigrator = {
        var migrator = DatabaseMigrator()
        migrator.registerMigration("0.1.0", migrate: createTables)
        migrator.registerMigration("0.1.0-isAllowed") {
            try $0.alter(table: "apps") { $0.add(column: "isAllowed", .boolean).notNull().defaults(to: true) }
        }
        migrator.registerMigration("0.1.0-removeCredentials") {
            try $0.alter(table: "apps") { t in
                t.drop(column: "identity")
                t.drop(column: "key")
            }
        }
        migrator.registerMigration("0.1.0-removeConnectionState") { db in
            try db.execute(sql: "DELETE FROM connections WHERE services = '[]'")
            try db.alter(table: "connections") { t in
                t.drop(column: "endedAt")
                t.drop(column: "isOpen")
            }
        }
        return migrator
    }()

    private static func createTables(_ db: Database) throws {
        try db.create(table: "preferences") { t in
            t.primaryKey("name", .text)
            t.column("data", .blob).notNull()
        }
        try db.create(table: "apps") { t in
            t.primaryKey("bundleID", .text)
            t.column("name", .text).notNull()
            t.column("icon", .blob).notNull()
            t.column("identity", .text).notNull()
            t.column("key", .blob).notNull()
            t.column("authorizedAt", .datetime).notNull()
        }
        try db.create(table: "connections") { t in
            t.primaryKey("id", .text)
            t.column("bundleID", .text).notNull().indexed().references("apps", onDelete: .cascade)
            t.column("startedAt", .datetime).notNull()
            t.column("endedAt", .datetime)
            t.column("isOpen", .boolean).notNull()
            t.column("services", .text).notNull()
        }
    }
}
