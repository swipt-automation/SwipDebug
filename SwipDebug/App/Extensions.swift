import Foundation
import UIKit
import os

extension Logger {
    nonisolated init(category: String) {
        self.init(subsystem: Bundle.main.bundleIdentifier!, category: category)
    }
}

extension UIDevice {
    static var isPad: Bool { current.userInterfaceIdiom == .pad }
}
