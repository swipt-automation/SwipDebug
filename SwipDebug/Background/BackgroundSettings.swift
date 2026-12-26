import Foundation
import Observation

enum BackgroundMode: String, Codable {
    case system
    case location
}

@Observable
final class BackgroundSettings {
    static let shared = BackgroundSettings()

    private enum Key {
        static let isEnabled = "runsInBackground"
        static let mode = "backgroundMode"
    }

    var isEnabled: Bool {
        didSet {
            store.set(isEnabled, for: Key.isEnabled)
            onChange?()
        }
    }

    var mode: BackgroundMode {
        didSet {
            store.set(mode, for: Key.mode)
            onChange?()
        }
    }

    @ObservationIgnored var onChange: (() -> Void)?
    private let store = PreferenceStore.shared

    init() {
        isEnabled = store.value(Bool.self, for: Key.isEnabled) ?? true
        let mode = UnsandboxedPlatform.isActive ? .system : store.value(BackgroundMode.self, for: Key.mode) ?? .system
        self.mode = mode == .system && !BackgroundAssertion.isSupported ? .location : mode
    }
}
