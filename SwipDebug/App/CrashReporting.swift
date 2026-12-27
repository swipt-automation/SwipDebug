import CrashReporter
import Foundation
import LibSwipDebug
import os

enum CrashReporting {
    private static let logger = Logger(category: "crash")
    private static let reporter = PLCrashReporter(configuration: PLCrashReporterConfig(
        signalHandlerType: .BSD, symbolicationStrategy: [], basePath: AppDirectory.crashReports.path))

    static func install() {
        var root = AppDirectory.crashReports
        var crashTime: Int64 = 0
        if let reporter, reporter.hasPendingCrashReport() {
            do {
                let pending = root.appending(path: "pending", directoryHint: .isDirectory)
                try FileManager.default.createDirectory(at: pending, withIntermediateDirectories: true)
                let data = try reporter.loadPendingCrashReportDataAndReturnError()
                try data.write(to: pending.appending(path: "native.plcrash"), options: .atomic)
                reporter.purgePendingCrashReport()
                let report = try PLCrashReport(data: data)
                if let date = report.systemInfo.timestamp {
                    crashTime = Int64(date.timeIntervalSince1970 * 1000)
                }
                if let text = PLCrashReportTextFormatter.stringValue(for: report, with: PLCrashReportTextFormatiOS) {
                    try text.write(to: pending.appending(path: "native.log"), atomically: true, encoding: .utf8)
                }
            } catch {
                logger.error("Import native crash report: \(error, privacy: .public)")
            }
        }

        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
        let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? ""
        var archivedPath = ""
        do {
            archivedPath = try startCrashReports(root.path, "\(version) (\(build))", ProcessInfo.processInfo.operatingSystemVersionString, crashTime)
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            try root.setResourceValues(values)
        } catch {
            logger.error("Start crash reports: \(error, privacy: .public)")
        }

        if let reporter {
            prepareCrashSignalHandlers()
            do {
                try reporter.enableAndReturnError()
                reinstallCrashSignalHandlers()
            } catch {
                logger.error("Enable native crash reports: \(error, privacy: .public)")
            }
        }

        guard !archivedPath.isEmpty else { return }
        do {
            let directory = URL(filePath: archivedPath, directoryHint: .isDirectory)
            try AppDatabase.authorizationSnapshot()?.write(to: directory.appending(path: "authorizations.json"), options: .atomic)
        } catch {
            logger.error("Save crash report authorizations: \(error, privacy: .public)")
        }
    }
}
