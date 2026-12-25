import Foundation
import os

nonisolated enum AppDirectory {
    static let logger = Logger(category: "storage")
    static let support = URL.applicationSupportDirectory
    static let caches = URL.cachesDirectory
    static let pairingRecord = support.appending(path: "PairingRecord.plist")

    static func reset() throws {
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
        for item in try FileManager.default.contentsOfDirectory(at: support, includingPropertiesForKeys: nil)
        where item.lastPathComponent != pairingRecord.lastPathComponent {
            try FileManager.default.removeItem(at: item)
        }
        for item in try FileManager.default.contentsOfDirectory(at: caches, includingPropertiesForKeys: nil) {
            try FileManager.default.removeItem(at: item)
        }
    }
}
