import Observation
import SwiftUI
import UIKit
import UserNotifications
import os

@Observable
final class ErrorAlert {
    static let shared = ErrorAlert()

    nonisolated private static let logger = Logger(category: "error")
    private static let permissionDeniedKey = "permissionDenied"

    private(set) var alert: AlertState?
    @ObservationIgnored private var queued: [AlertState] = []
    @ObservationIgnored private var hasRequestedNotifications = false

    func prepareNotifications() {
        guard !hasRequestedNotifications else { return }
        hasRequestedNotifications = true
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { _, error in
            if let error {
                Self.logger.error("Request notification authorization: \(error, privacy: .public)")
            }
        }
    }

    func report(_ failure: String, error: any Error, retry: (() -> Void)? = nil) {
        report(AlertState(failure, error: error, retry: retry))
    }

    func report(_ alert: AlertState) {
        Self.logger.error("\(alert.title, privacy: .public): \(alert.message, privacy: .public)")
        guard enqueue(alert), UIApplication.shared.applicationState == .background else { return }
        let content = UNMutableNotificationContent()
        content.title = alert.title
        content.body = alert.message
        content.sound = .default
        if alert.isPermissionDenied {
            content.userInfo = [Self.permissionDeniedKey: true]
        }
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: Self.identifier(of: alert), content: content, trigger: nil)) { error in
            if let error {
                Self.logger.error("Post the error notification: \(error, privacy: .public)")
            }
        }
    }

    func reopen(_ notification: UNNotificationContent) {
        if notification.userInfo[Self.permissionDeniedKey] as? Bool == true {
            enqueue(AlertState(permissionDenied: notification.title, reason: notification.body))
        } else {
            enqueue(AlertState(notification.title, message: notification.body))
        }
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
        guard !queued.isEmpty else { return }
        if let coordinator = activeTransitionCoordinator() {
            coordinator.animate(alongsideTransition: nil) { _ in
                DispatchQueue.main.async { self.presentNext() }
            }
        } else {
            DispatchQueue.main.async { self.presentNext() }
        }
    }

    private func presentNext() {
        guard alert == nil, !queued.isEmpty else { return }
        alert = queued.removeFirst()
    }

    private func activeTransitionCoordinator() -> (any UIViewControllerTransitionCoordinator)? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        var controller = scenes.first(where: { $0.activationState == .foregroundActive })?.keyWindow?.rootViewController
        while let presented = controller?.presentedViewController {
            if let coordinator = presented.transitionCoordinator ?? controller?.transitionCoordinator {
                return coordinator
            }
            controller = presented
        }
        return controller?.transitionCoordinator
    }

    private static func identifier(of alert: AlertState) -> String {
        "\(alert.title)\n\(alert.message)"
    }
}

private struct ErrorAlertPresenter: ViewModifier {
    let isActive: Bool
    private let errors = ErrorAlert.shared

    func body(content: Content) -> some View {
        content.alert(
            errors.alert?.title ?? "",
            isPresented: Binding(get: { isActive && errors.alert != nil }, set: { if !$0, isActive { errors.dismiss() } }),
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
    func errorAlert(isActive: Bool = true) -> some View {
        modifier(ErrorAlertPresenter(isActive: isActive))
    }
}
