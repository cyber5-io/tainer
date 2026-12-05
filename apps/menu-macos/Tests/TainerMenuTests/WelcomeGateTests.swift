import XCTest
@testable import TainerMenu

final class WelcomeGateTests: XCTestCase {
    private var root: URL!

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("welcome-gate-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        // Restore write permission so the temp tree can be removed.
        let fm = FileManager.default
        if let enumerator = fm.enumerator(at: root, includingPropertiesForKeys: nil) {
            for case let url as URL in enumerator {
                try? fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
            }
        }
        try? fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: root.path)
        try? fm.removeItem(at: root)
    }

    private func gate(in dir: String = "config") -> WelcomeGate {
        WelcomeGate(flagURL: root.appendingPathComponent(dir, isDirectory: true)
            .appendingPathComponent("menu-welcomed"))
    }

    func testShowsWhenFlagMissing() {
        XCTAssertTrue(gate().shouldShow(login: .signedOut))
        XCTAssertTrue(gate().shouldShow(login: .unknown))
    }

    func testSuppressedWhenFlagPresent() throws {
        let g = gate()
        g.markWelcomed()
        XCTAssertFalse(g.shouldShow(login: .signedOut))
        XCTAssertFalse(g.shouldShow(login: .unknown))
    }

    func testSignedInWritesFlagAndSuppresses() {
        let g = gate()
        XCTAssertFalse(g.shouldShow(login: .signedIn(email: "a@b.co")))
        XCTAssertTrue(FileManager.default.fileExists(atPath: g.flagURL.path))
        XCTAssertFalse(g.shouldShow(login: .signedOut))
    }

    func testUnwritableFlagDirMeansWelcomed() throws {
        let dir = root.appendingPathComponent("locked", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try FileManager.default.setAttributes([.posixPermissions: 0o555], ofItemAtPath: dir.path)
        let g = WelcomeGate(flagURL: dir.appendingPathComponent("menu-welcomed"))
        XCTAssertFalse(g.shouldShow(login: .signedOut))
        XCTAssertFalse(g.shouldShow(login: .unknown))
    }

    func testMarkWelcomedCreatesFile() throws {
        let g = gate(in: "deep/nested/config")
        g.markWelcomed()
        let path = g.flagURL.path
        XCTAssertTrue(FileManager.default.fileExists(atPath: path))
        let perms = try FileManager.default.attributesOfItem(atPath: path)[.posixPermissions] as? Int
        XCTAssertEqual(perms, 0o644)
    }
}
