import SwiftUI
import UIKit

@MainActor
public struct SwipDebugSetupView: View {
    private enum Action {
        case get, open, authorize, check

        var title: Text {
            switch self {
            case .get: Text("Get SwipDebug", bundle: .module)
            case .open: Text("Open SwipDebug", bundle: .module)
            case .authorize: Text("Authorize", bundle: .module)
            case .check: Text("Retry", bundle: .module)
            }
        }
    }

    private struct Failure {
        let title: String
        let error: SwipDebugError
    }

    private let purpose: String
    private let onAuthorized: () -> Void
    private let onBlocked: ((SwipDebugError) -> Void)?
    private let onSkip: (() -> Void)?

    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    @State private var action: Action?
    @State private var failure: Failure?
    @State private var task: Task<Void, Never>?

    public init(
        purpose: String,
        onAuthorized: @escaping () -> Void,
        onBlocked: ((SwipDebugError) -> Void)? = nil,
        onSkip: (() -> Void)? = nil
    ) {
        self.purpose = purpose
        self.onAuthorized = onAuthorized
        self.onBlocked = onBlocked
        self.onSkip = onSkip
    }

    public var body: some View {
        GeometryReader { proxy in
            ScrollView {
                VStack(spacing: 24) {
                    Image("Thread", bundle: .module)
                        .foregroundStyle(.tint)
                        .accessibilityHidden(true)
                    Text("Set Up SwipDebug", bundle: .module)
                        .font(.largeTitle.bold())
                    Text(verbatim: purpose)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: 520)
                    if task != nil {
                        ProgressView()
                    }
                }
                .multilineTextAlignment(.center)
                .padding(.horizontal, 32)
                .padding(.vertical, 24)
                .frame(maxWidth: .infinity, minHeight: proxy.size.height)
            }
        }
        .safeAreaInset(edge: .bottom) {
            VStack(spacing: 8) {
                if let action {
                    Button {
                        run(action)
                    } label: {
                        action.title
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(SetupButtonStyle(primary: true))
                    .disabled(task != nil)
                    .accessibilityIdentifier("swipdebug-setup")
                }
                if let onSkip {
                    Button {
                        task?.cancel()
                        onSkip()
                    } label: {
                        Text("Skip", bundle: .module)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(SetupButtonStyle(primary: false))
                }
            }
            .controlSize(.large)
            .frame(maxWidth: 480)
            .padding(.horizontal, 32)
            .padding(.vertical, 8)
        }
        .navigationBarTitleDisplayMode(.inline)
        .task(id: scenePhase) {
            if scenePhase == .active, failure == nil {
                run(.check)
            }
        }
        .onDisappear {
            task?.cancel()
            task = nil
        }
        .alert(failure?.title ?? "", isPresented: Binding {
            failure != nil
        } set: { presented in
            if !presented { failure = nil }
        }, presenting: failure) { failure in
            switch failure.error {
            case .denied, .notReady:
                Button { run(.open) } label: { Text("Open SwipDebug", bundle: .module) }
            case .localNetworkDenied:
                Button {
                    openURL(URL(string: UIApplication.openSettingsURLString)!)
                } label: {
                    Text("Open Settings", bundle: .module)
                }
            default:
                Button {
                    UIPasteboard.general.string = "\(failure.title)\n\(failure.error.localizedDescription)"
                } label: {
                    Text("Copy", bundle: .module)
                }
            }
            Button(role: .cancel) {} label: { Text("OK", bundle: .module) }
        } message: { failure in
            Text(verbatim: failure.error.localizedDescription)
        }
    }

    private func run(_ operation: Action) {
        guard task == nil else { return }
        task = Task {
            do {
                switch operation {
                case .get:
                    openURL(URL(string: "https://github.com/swipt-automation/SwipDebug#installation")!)
                case .check:
                    try await SwipDebug.checkAuthorization()
                case .authorize:
                    try await SwipDebug.requestAuthorization(purpose: purpose)
                case .open:
                    try await SwipDebug.open()
                }
                guard !Task.isCancelled else { return }
                task = nil
                if operation == .check || operation == .authorize { onAuthorized() }
            } catch {
                guard !Task.isCancelled else { return }
                task = nil
                let reason = error as? SwipDebugError ?? .unavailable(diagnostics: error.localizedDescription)
                onBlocked?(reason)
                switch reason {
                case .notInstalled:
                    action = .get
                    return
                case .notRunning:
                    action = .open
                    return
                case .notAuthorized, .canceled:
                    action = .authorize
                    return
                case .denied, .notReady, .openFailed:
                    action = .open
                default:
                    action = .check
                }
                let title = operation == .open
                    ? String(localized: "Couldn’t Open SwipDebug", bundle: .module)
                    : String(localized: "Couldn’t Connect to SwipDebug", bundle: .module)
                failure = Failure(title: title, error: reason)
            }
        }
    }
}

private struct SetupButtonStyle: PrimitiveButtonStyle {
    let primary: Bool

    @ViewBuilder
    func makeBody(configuration: Configuration) -> some View {
        if #available(iOS 26, *) {
            if primary {
                Button(configuration).buttonStyle(.glassProminent)
            } else {
                Button(configuration).buttonStyle(.glass)
            }
        } else if primary {
            Button(configuration).buttonStyle(.borderedProminent)
        } else {
            Button(configuration).buttonStyle(.bordered)
        }
    }
}
