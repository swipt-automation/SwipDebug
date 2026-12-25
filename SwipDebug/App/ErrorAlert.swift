import Observation
import SwiftUI
import UIKit
import UserNotifications
import os

@Observable
final class ErrorAlert {
    static let shared = ErrorAlert()

    nonisolated private static let logger = Logger(category: "error")

    private(set) var alert: AlertState?
    @ObservationIgnored private var queued: [AlertState] = []

    func report(_ failure: String, error: any Error) {
        report(AlertState(failure, error: error))
    }

    func report(_ alert: AlertState) {
        Self.logger.error("\(alert.title, privacy: .public): \(alert.message, privacy: .public)")
        guard enqueue(alert), UIApplication.shared.applicationState == .background else { return }
        let content = UNMutableNotificationContent()
        content.title = alert.title
        content.body = alert.message
        content.sound = .default
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: Self.identifier(of: alert), content: content, trigger: nil)) { error in
            if let error {
                Self.logger.error("Post the error notification: \(error, privacy: .public)")
            }
        }
    }

    func reopen(_ notification: UNNotificationContent) {
        enqueue(AlertState(notification.title, message: notification.body))
    }

    @discardableResult
    private func enqueue(_ alert: AlertState) -> Bool {
        guard !([self.alert].compactMap(\.self) + queued).contains(where: { $0.title == alert.title && $0.message == alert.message }) else { return false }
        if self.alert == nil, queued.isEmpty {
            self.alert = alert
        } else {
            queued.append(alert)
        }
        return true
    }

    fileprivate func dismiss() {
        if let alert {
            UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [Self.identifier(of: alert)])
        }
        alert = nil
        DispatchQueue.main.async { [self] in
            guard alert == nil, !queued.isEmpty else { return }
            alert = queued.removeFirst()
        }
    }

    private static func identifier(of alert: AlertState) -> String {
        "\(alert.title)\n\(alert.message)"
    }
}

private struct ErrorAlertPresenter: ViewModifier {
    private let errors = ErrorAlert.shared

    func body(content: Content) -> some View {
        content.alert(
            errors.alert?.title ?? "",
            isPresented: Binding(get: { errors.alert != nil }, set: { if !$0 { errors.dismiss() } }),
            presenting: errors.alert
        ) { alert in
            ForEach(alert.actions, id: \.label) { action in
                Button(action.label, role: action.role, action: action.perform)
            }
        } message: { alert in
            Text(alert.message)
        }
    }
}

extension View {
    func errorAlert() -> some View {
        modifier(ErrorAlertPresenter())
    }
}
