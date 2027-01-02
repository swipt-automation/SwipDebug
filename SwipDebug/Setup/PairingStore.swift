import Foundation
import LibSwipDebug
import Observation
import os

@Observable
final class PairingStore {
    static let shared = PairingStore()

    private static let directPairingSuggestedKey = "directPairingSuggested"

    private(set) var record: PairingRecord?
    private(set) var revision = 0
    @ObservationIgnored var onChange: ((PairingRecord?) -> Void)?

    var isPaired: Bool { record != nil }

    private init() {
        let data: Data
        do {
            data = try Data(contentsOf: AppDirectory.pairingRecord)
        } catch CocoaError.fileReadNoSuchFile {
            return
        } catch {
            ErrorAlert.shared.report(String(localized: "Couldn’t Read the Pairing Record"), error: error)
            return
        }
        do {
            record = try parsePairingRecord(data)
        } catch {
            AppDirectory.logger.error("remove unreadable pairing record: \(error, privacy: .public)")
            try? FileManager.default.removeItem(at: AppDirectory.pairingRecord)
        }
    }

    func save(_ record: PairingRecord) throws {
        try FileManager.default.createDirectory(at: AppDirectory.support, withIntermediateDirectories: true)
        var url = AppDirectory.pairingRecord
        try record.encoded().write(to: url, options: .atomic)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try url.setResourceValues(values)
        self.record = record
        revision += 1
        markDirectPairingSuggested()
        onChange?(record)
    }

    func clear() {
        try? FileManager.default.removeItem(at: AppDirectory.pairingRecord)
        record = nil
        onChange?(nil)
    }

    func shouldSuggestDirectPairing(isDirect: Bool) async -> Bool {
        guard !UnsandboxedPlatform.hasRemotedAccess, let record,
              PreferenceStore.shared.value(Bool.self, for: Self.directPairingSuggestedKey) != true else { return false }
        if !isDirect {
            guard record.isLockdown() else { return true }
            guard let isReady = try? await probeLocalLockdown(), !Task.isCancelled, self.record === record else { return false }
            if !isReady { return true }
        }
        markDirectPairingSuggested()
        return false
    }

    func markDirectPairingSuggested() {
        PreferenceStore.shared.set(true, for: Self.directPairingSuggestedKey)
    }
}
