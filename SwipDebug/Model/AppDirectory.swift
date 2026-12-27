import Foundation
import os

nonisolated enum AppDirectory {
    static let logger = Logger(category: "storage")
    static let support = URL.applicationSupportDirectory
    static let pairingRecord = support.appending(path: "PairingRecord.plist")
    static let crashReports = support.appending(path: "crash_reports", directoryHint: .isDirectory)

    static func reset() throws {
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
        for item in try FileManager.default.contentsOfDirectory(at: support, includingPropertiesForKeys: nil)
        where item.lastPathComponent != pairingRecord.lastPathComponent && item.lastPathComponent != crashReports.lastPathComponent {
            try FileManager.default.removeItem(at: item)
        }
    }
}
