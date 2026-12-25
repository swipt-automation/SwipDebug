import SwiftUI

struct ContentView: View {
    @State private var devices: [Device] = []
    @State private var isConnecting = false
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            List(devices) { device in
                Section {
                    NavigationLink("Processes") { ProcessesView(device: device) }
                    Button("Disconnect", role: .destructive) {
                        devices.removeAll { $0.id == device.id }
                        Task { await device.disconnect() }
                    }
                }
            }
            .navigationTitle("Tunnels")
            .toolbar {
                if isConnecting {
                    ProgressView()
                } else {
                    Button("Connect") { Task { await connect() } }
                }
            }
            .failureAlert("Couldn’t Connect", $failure)
        }
    }

    private func connect() async {
        isConnecting = true
        defer { isConnecting = false }
        let device = Device()
        do {
            try await device.connect()
            devices.append(device)
        } catch {
            await device.disconnect()
            failure = error.localizedDescription
        }
    }
}

private struct ProcessesView: View {
    let device: Device
    @State private var processes: [Device.Process]?
    @State private var failure: String?

    var body: some View {
        List(processes ?? []) { process in
            LabeledContent(process.executable, value: process.id, format: .number.grouping(.never))
        }
        .overlay {
            if processes == nil {
                ProgressView()
            }
        }
        .navigationTitle("Processes")
        .task {
            do {
                processes = try await device.processes()
            } catch {
                processes = []
                failure = error.localizedDescription
            }
        }
        .failureAlert("Couldn’t List Processes", $failure)
    }
}

extension View {
    fileprivate func failureAlert(_ title: LocalizedStringKey, _ failure: Binding<String?>) -> some View {
        alert(title, isPresented: .constant(failure.wrappedValue != nil)) {
            Button("OK") { failure.wrappedValue = nil }
        } message: {
            Text(failure.wrappedValue ?? "")
        }
    }
}
