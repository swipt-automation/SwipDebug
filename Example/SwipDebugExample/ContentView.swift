import SwipDebugKit
import SwiftUI

struct ContentView: View {
    @Environment(\.scenePhase) private var scenePhase
    @State private var availability: SwipDebug.Availability?
    @State private var processes: [SwipDebug.Process]?
    @State private var isChecking = true
    @State private var isLoading = false
    @State private var failure: (title: String, message: String)?

    var body: some View {
        NavigationStack {
            Group {
                if let processes {
                    List(processes) { process in
                        LabeledContent(process.executable, value: process.pid, format: .number.grouping(.never))
                    }
                    .refreshable { await loadProcesses() }
                } else if isChecking || isLoading {
                    ProgressView()
                } else {
                    switch availability {
                    case .notInstalled:
                        Link("Get SwipDebug", destination: URL(string: "https://github.com/swipt-automation/SwipDebug#installation")!)
                    case .installed:
                        Button("Open SwipDebug") { Task { await openSwipDebug() } }
                    case .unavailable(let reason):
                        VStack(spacing: 12) {
                            Text(reason)
                                .foregroundStyle(.secondary)
                                .multilineTextAlignment(.center)
                            Button("Open SwipDebug") { Task { await openSwipDebug() } }
                        }
                        .padding()
                    case .running:
                        Button("List Processes") { Task { await loadProcesses() } }
                    case nil:
                        Button("Retry") { Task { await refreshAvailability() } }
                    }
                }
            }
            .navigationTitle("Processes")
            .task(id: scenePhase) {
                if scenePhase == .active, !isLoading { await refreshAvailability() }
            }
            .alert(
                failure?.title ?? "",
                isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })
            ) {
                Button("OK") { failure = nil }
            } message: {
                Text(failure?.message ?? "")
            }
        }
    }

    private func refreshAvailability() async {
        isChecking = true
        defer { isChecking = false }
        do {
            availability = try await SwipDebug.availability()
            if availability != .running { processes = nil }
        } catch is CancellationError {
        } catch {
            availability = nil
            processes = nil
            failure = ("Couldn’t Connect to SwipDebug", error.localizedDescription)
        }
    }

    private func openSwipDebug() async {
        do {
            try await SwipDebug.open()
        } catch SwipDebugError.canceled {
        } catch {
            failure = ("Couldn’t Open SwipDebug", error.localizedDescription)
            await refreshAvailability()
        }
    }

    private func loadProcesses() async {
        isLoading = true
        defer { isLoading = false }
        do {
            if processes == nil {
                try await SwipDebug.requestAuthorization(purpose: "Show the processes running on this device.")
            }
            processes = try await SwipDebug.processes()
        } catch is CancellationError {
        } catch SwipDebugError.canceled {
        } catch {
            failure = ("Couldn’t List Processes", error.localizedDescription)
            await refreshAvailability()
        }
    }
}
