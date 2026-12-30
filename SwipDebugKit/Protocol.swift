import Foundation

extension Connection {
    static let newline = UInt8(ascii: "\n")

    struct Request: Encodable {
        let method: String
        var bundleID: String?
        var purpose: String?
        var service: String?
        var port: UInt16?
        var process: pid_t?
        var arguments: [String]?
        var environment: [String: String]?
        var script: String?
        var ticket: String?

        func encoded() throws -> Data {
            try JSONEncoder().encode(self) + [Connection.newline]
        }
    }

    struct Response<Value: Decodable>: Decodable {
        struct Failure: Decodable {
            let code: String
            let message: String
        }

        let result: Value?
        let error: Failure?
    }
}
