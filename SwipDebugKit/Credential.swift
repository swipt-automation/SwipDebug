import Foundation

struct Credential: Decodable, Sendable {
    static let keyLength = 32

    private static let directories = [
        FileManager.default.temporaryDirectory,
        FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0],
    ]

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
}

struct Challenge: Decodable, Sendable {
    let identity: String
}
