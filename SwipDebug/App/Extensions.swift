import Foundation
import UIKit
import os

extension Logger {
    nonisolated init(category: String) {
        self.init(subsystem: Bundle.main.bundleIdentifier!, category: category)
    }
}

extension Bundle {
    nonisolated var displayName: String {
        object(forInfoDictionaryKey: "CFBundleDisplayName") as? String ?? "SwipDebug"
    }
}

extension UIDevice {
    static var isPad: Bool { current.userInterfaceIdiom == .pad }
}
