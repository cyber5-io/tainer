import XCTest
@testable import TainerMenu

@MainActor
final class WelcomeControllerTests: XCTestCase {
    private var root: URL!
    private var ready = false
    private var opened: [URL] = []
    private var kicks = 0
    private var shows = 0
    private var closes = 0
    private var login: LoginState = .signedOut

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("welcome-controller-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws { try? FileManager.default.removeItem(at: root) }

    private struct Opener: BrowserOpener {
        let record: @MainActor (URL) -> Void
        @MainActor func open(_ url: URL) { record(url) }
    }

    private struct Presenter: WelcomePresenting {
        let onShow: @MainActor () -> Void
        let onClose: @MainActor () -> Void
        @MainActor func show(_ model: WelcomeModel) { onShow() }
        @MainActor func close() { onClose() }
    }

    private var flagURL: URL { root.appendingPathComponent("tainer/menu-welcomed") }

    private func makeController(cap: @escaping @Sendable () async -> Void = { try? await Task.sleep(for: .seconds(3600)) }) -> WelcomeController {
        WelcomeController(
            gate: WelcomeGate(flagURL: flagURL),
            login: { self.login },
            kickStack: { self.kicks += 1 },
            isReady: { self.ready },
            browser: Opener { self.opened.append($0) },
            presenter: Presenter(onShow: { self.shows += 1 }, onClose: { self.closes += 1 }),
            readinessCap: cap)
    }

    func testOnLaunchShowsOnceAndMarks() {
        let c = makeController()
        c.onLaunch()
        XCTAssertEqual(shows, 1)
        XCTAssertTrue(FileManager.default.fileExists(atPath: flagURL.path))
        c.onLaunch()
        XCTAssertEqual(shows, 1)
    }

    func testSignedInLaunchShowsNothingAndKicksNothing() {
        login = .signedIn(email: "a@b.c")
        makeController().onLaunch()
        XCTAssertEqual(shows, 0)
        XCTAssertEqual(kicks, 0)
    }

    func testAutostartKicksStackOnce() {
        let c = makeController()
        c.onLaunch()
        c.onLaunch()
        XCTAssertEqual(kicks, 1)
    }

    func testButtonBeforeReadyOpensOnce() async {
        let c = makeController()
        c.onLaunch()
        c.createAccount()
        XCTAssertTrue(c.model.starting)
        XCTAssertTrue(opened.isEmpty)
        ready = true
        c.readinessChanged()
        c.readinessChanged()
        XCTAssertEqual(opened, [WelcomeLinks.signup])
        XCTAssertEqual(closes, 1)
    }

    func testButtonAfterReadyOpensImmediately() {
        let c = makeController()
        c.onLaunch()
        ready = true
        c.signIn()
        XCTAssertEqual(opened, [WelcomeLinks.signIn])
        XCTAssertFalse(c.model.starting)
        c.readinessChanged()
        XCTAssertEqual(opened.count, 1)
    }

    func testReshowDoesNotAutostart() {
        let c = makeController()
        c.showWelcome(autostart: false)
        XCTAssertEqual(shows, 1)
        XCTAssertEqual(kicks, 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: flagURL.path))
    }

    func testNinetySecondCapOpensAnywayOnce() async {
        let c = makeController(cap: {})
        c.onLaunch()
        c.createAccount()
        for _ in 0..<50 where opened.isEmpty { try? await Task.sleep(for: .milliseconds(20)) }
        XCTAssertEqual(opened, [WelcomeLinks.signup])
        ready = true
        c.readinessChanged()
        XCTAssertEqual(opened.count, 1)
    }

    func testSkipClosesOnly() {
        let c = makeController()
        c.onLaunch()
        c.skip()
        XCTAssertEqual(closes, 1)
        XCTAssertTrue(opened.isEmpty)
    }

    func testSkipWhileStartingCancelsPendingOpen() async {
        let c = makeController(cap: { try? await Task.sleep(for: .milliseconds(50)) })
        c.onLaunch()
        c.createAccount()
        c.skip()
        XCTAssertFalse(c.model.starting)
        ready = true
        c.readinessChanged()
        try? await Task.sleep(for: .milliseconds(150))
        XCTAssertTrue(opened.isEmpty)
    }

    func testWindowCloseWhileStartingCancelsPendingOpen() async {
        let c = makeController(cap: { try? await Task.sleep(for: .milliseconds(50)) })
        c.onLaunch()
        c.signIn()
        c.windowClosed()
        XCTAssertFalse(c.model.starting)
        ready = true
        c.readinessChanged()
        try? await Task.sleep(for: .milliseconds(150))
        XCTAssertTrue(opened.isEmpty)
    }

    func testLaunchProceedsWhenLoginRefreshHangs() async {
        let c = makeController()
        await c.launch(refresh: { try? await Task.sleep(for: .seconds(3600)) }, wait: .milliseconds(20))
        XCTAssertEqual(shows, 1)
        XCTAssertEqual(kicks, 1)
    }
}
