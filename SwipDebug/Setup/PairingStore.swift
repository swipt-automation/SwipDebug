import Foundation
import LibSwipDebug
import Observation

@Observable
final class PairingStore {
    static let shared = PairingStore()

    private(set) var record: PairingRecord?
    @ObservationIgnored var onChange: ((PairingRecord?) -> Void)?

    var isPaired: Bool { record != nil }

    private init() {
        do {
            record = try parsePairingRecord(Data(contentsOf: AppDirectory.pairingRecord))
        } catch CocoaError.fileReadNoSuchFile {
        } catch {
            ErrorAlert.shared.report(String(localized: "Couldn’t Read the Pairing Record"), error: error)
        }
    }

    func save(_ record: PairingRecord) throws {
        try FileManager.default.createDirectory(at: AppDirectory.support, withIntermediateDirectories: true)
        try record.encoded().write(to: AppDirectory.pairingRecord, options: .atomic)
        self.record = record
        onChange?(record)
    }

    func clear() {
        try? FileManager.default.removeItem(at: AppDirectory.pairingRecord)
        record = nil
        onChange?(nil)
    }
}
