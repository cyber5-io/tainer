import AppKit
import Testing
@testable import TainerMenu

@Suite struct AppIconTests {
    /// The repo's Resources/tainer-menu.icns is what packaging ships at
    /// Contents/Resources; the loader must read it so alerts show our icon.
    @Test func loadsTheShippedIcns() throws {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent() // TainerMenuTests
            .deletingLastPathComponent() // Tests
            .deletingLastPathComponent() // menu-macos
            .appendingPathComponent("Resources")
        let bundle = try #require(Bundle(path: dir.path))
        let image = AppIcon.load(from: bundle)
        #expect(image != nil)
        #expect((image?.size.width ?? 0) > 0)
    }

    /// A bundle without the icns (dev runs outside the .app) means no icon,
    /// never a crash — the alert then keeps the system default.
    @Test func missingIcnsIsNil() throws {
        let empty = try #require(Bundle(path: NSTemporaryDirectory()))
        #expect(AppIcon.load(from: empty) == nil)
    }
}
