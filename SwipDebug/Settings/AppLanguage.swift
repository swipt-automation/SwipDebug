import Foundation

enum AppLanguage {
    private static let key = "AppleLanguages"

    static var available: [String] {
        Bundle.main.localizations.filter { $0 != "Base" }.sorted { name(of: $0).localizedStandardCompare(name(of: $1)) == .orderedAscending }
    }

    static var selected: String? {
        guard let current = (UserDefaults.standard.persistentDomain(forName: Bundle.main.bundleIdentifier!)?[key] as? [String])?.first else { return nil }
        return Bundle.preferredLocalizations(from: available, forPreferences: [current]).first
    }

    static func select(_ code: String?) {
        if let code {
            UserDefaults.standard.set([code], forKey: key)
        } else {
            UserDefaults.standard.removeObject(forKey: key)
        }
    }

    static func systemDefaultName(in selected: String?) -> String {
        let system = UserDefaults.standard.persistentDomain(forName: UserDefaults.globalDomain)?[key] as? [String] ?? Locale.preferredLanguages
        guard let code = selected ?? Bundle.preferredLocalizations(from: available, forPreferences: system).first else {
            return String(localized: "System Default")
        }
        return String(localized: LocalizedStringResource("System Default", locale: Locale(identifier: code)))
    }

    static func name(of code: String) -> String {
        Locale(identifier: code).localizedString(forIdentifier: code) ?? code
    }
}
