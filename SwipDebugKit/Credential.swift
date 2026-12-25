import Foundation

struct Credential: Codable, Sendable {
    static let keyLength = 32

    private static let directories = [
        FileManager.default.temporaryDirectory,
        FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0],
    ]
    private static let file = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        .appendingPathComponent("SwipDebug.json")

    let identity: String
    let key: Data

    init?(_ challenge: Challenge) {
        guard UUID(uuidString: challenge.identity) != nil,
            let key = Self.directories.lazy.compactMap({ try? Data(contentsOf: $0.appendingPathComponent(challenge.identity)) }).first,
            key.count == Self.keyLength
        else { return nil }
        identity = challenge.identity
        self.key = key
    }

    static func saved() -> Credential? {
        guard let data = try? Data(contentsOf: file) else { return nil }
        return try? JSONDecoder().decode(Credential.self, from: data)
    }

    func save() throws {
        var file = Self.file
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try JSONEncoder().encode(self).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try file.setResourceValues(values)
    }

    func remove() {
        if Self.saved()?.identity == identity {
            try? FileManager.default.removeItem(at: Self.file)
        }
    }
}

struct Challenge: Decodable, Sendable {
    let identity: String
}
