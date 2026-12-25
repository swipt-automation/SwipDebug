import BackgroundTasks
import Foundation
import os

@available(iOS 27, *)
final class ContinuedTask {
    nonisolated private static let logger = Logger(category: "background")
    private static let unitsPerStep: Int64 = 1000

    var isRunning: Bool { task != nil }

    private let identifier: String
    private let expired: () -> Void
    private var task: BGContinuedProcessingTask?
    private var heartbeat: Timer?
    private var isFinished = false
    private var succeeded = false
    private var title: String
    private var subtitle: String
    private var completed = unitsPerStep

    init(kind: String, title: String, subtitle: String, expired: @escaping () -> Void) {
        self.title = title
        self.subtitle = subtitle
        self.expired = expired
        // AltStore replaces CFBundleIdentifier without rewriting BGTaskSchedulerPermittedIdentifiers
        // (AltStore 56854e6, AltStore/Operations/ResignAppOperation.swift:112-152); SideStore rewrites both
        // (SideStore 0dd743f, SideStore/Core/Operations/PipelineOperations/ResignAppOperation.swift:132-141).
        let permitted = Bundle.main.object(forInfoDictionaryKey: "BGTaskSchedulerPermittedIdentifiers") as! [String]
        identifier = permitted.first { $0.hasSuffix(".\(kind).*") }!.dropLast() + UUID().uuidString
        submit()
    }

    private func submit() {
        let registered = BGTaskScheduler.shared.register(forTaskWithIdentifier: identifier, using: .main) { task in
            nonisolated(unsafe) let task = task as! BGContinuedProcessingTask
            MainActor.assumeIsolated { self.launched(task) }
        }
        guard registered else {
            Self.logger.error("Couldn't register the background task \(self.identifier, privacy: .public)")
            return
        }
        let request = BGContinuedProcessingTaskRequest(identifier: identifier, title: title, subtitle: subtitle)
        request.strategy = .fail
        Task {
            do {
                try await BGTaskScheduler.shared.submitTaskRequest(request)
            } catch {
                Self.logger.error("Couldn't submit the background task \(self.identifier, privacy: .public): \(error, privacy: .public)")
            }
        }
    }

    func update(title: String, subtitle: String) {
        self.title = title
        self.subtitle = subtitle
        task?.updateTitle(title, subtitle: subtitle)
    }

    func complete(title: String, subtitle: String) {
        update(title: title, subtitle: subtitle)
        completed = 2 * Self.unitsPerStep
        succeeded = true
        reportProgress()
    }

    func finish() {
        guard !isFinished else { return }
        isFinished = true
        heartbeat?.invalidate()
        heartbeat = nil
        if let task {
            task.setTaskCompleted(success: succeeded)
            self.task = nil
        } else {
            BGTaskScheduler.shared.cancel(taskRequestWithIdentifier: identifier)
        }
    }

    private func launched(_ task: BGContinuedProcessingTask) {
        guard !isFinished else {
            task.setTaskCompleted(success: succeeded)
            return
        }
        self.task = task
        task.expirationHandler = { [weak self] in
            DispatchQueue.main.async { self?.expire() }
        }
        task.progress.totalUnitCount = 2 * Self.unitsPerStep
        task.updateTitle(title, subtitle: subtitle)
        reportProgress()
        heartbeat = Timer.scheduledTimer(withTimeInterval: 5, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.completed += 1
                self.reportProgress()
            }
        }
    }

    private func reportProgress() {
        task?.progress.completedUnitCount = completed
    }

    private func expire() {
        guard !isFinished else { return }
        expired()
    }
}
