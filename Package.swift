// swift-tools-version: 6.0

import PackageDescription

let package = Package(
    name: "SwipDebug",
    defaultLocalization: "en",
    platforms: [.iOS(.v15)],
    products: [
        .library(name: "SwipDebugKit", targets: ["SwipDebugKit"])
    ],
    targets: [
        .target(name: "SwipDebugKit", path: "SwipDebugKit", resources: [.process("Resources")])
    ]
)
