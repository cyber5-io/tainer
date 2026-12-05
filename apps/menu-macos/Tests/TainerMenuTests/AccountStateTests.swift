import XCTest
@testable import TainerMenu

final class AccountStateTests: XCTestCase {
    private func parse(_ json: String?, exit: Int32 = 0) -> LoginState {
        AccountState.parse(whoamiJSON: json.map { Data($0.utf8) }, exitCode: exit)
    }

    func testWhoamiLoggedInParses() {
        XCTAssertEqual(parse(#"{"v":1,"loggedIn":true,"email":"a@b.co"}"#), .signedIn(email: "a@b.co"))
        XCTAssertEqual(parse(#"{"v":1,"loggedIn":true}"#), .signedIn(email: nil))
    }

    func testWhoamiLoggedOutParses() {
        XCTAssertEqual(parse(#"{"v":1,"loggedIn":false}"#), .signedOut)
    }

    func testWhoamiGarbageIsAmbiguous() {
        XCTAssertEqual(parse("not json"), .unknown)
        XCTAssertEqual(parse(nil), .unknown)
        XCTAssertEqual(parse(#"{"v":1}"#), .unknown)
        XCTAssertEqual(parse(#"{"v":1,"error":{"code":"id-unreachable","message":"x"}}"#), .unknown)
        XCTAssertEqual(parse(#"{"v":1,"loggedIn":"false"}"#), .unknown)
    }

    func testWhoamiNonZeroExitIsAmbiguous() {
        XCTAssertEqual(parse(#"{"v":1,"loggedIn":false}"#, exit: 1), .unknown)
    }

    @MainActor
    func testRefresherAppliesParsedState() async {
        let runner = FakeRunner([.stream(lines: [#"{"v":1,"loggedIn":false}"#], status: 0)])
        let refresher = AccountRefresher(runner: runner, locate: { "/bin/tainer" })
        let state = await refresher.fetch()
        XCTAssertEqual(state, .signedOut)
        XCTAssertEqual(runner.arguments, [["whoami", "--json"]])
    }

    @MainActor
    func testRefresherUnknownWhenSpawnFails() async {
        let refresher = AccountRefresher(runner: FakeRunner([.spawnFailure]), locate: { "/bin/tainer" })
        let state = await refresher.fetch()
        XCTAssertEqual(state, .unknown)
        let none = AccountRefresher(runner: FakeRunner([]), locate: { nil })
        let noneState = await none.fetch()
        XCTAssertEqual(noneState, .unknown)
    }

    @MainActor
    func testAmbiguousAnswerKeepsKnownState() async {
        let runner = FakeRunner([
            .stream(lines: [#"{"v":1,"loggedIn":false}"#], status: 0),
            .stream(lines: ["garbage"], status: 1),
        ])
        let tracker = LoginTracker(refresher: AccountRefresher(runner: runner, locate: { "/bin/tainer" }))
        await tracker.refresh()
        XCTAssertEqual(tracker.state, .signedOut)
        await tracker.refresh()
        XCTAssertEqual(tracker.state, .signedOut)
    }

    @MainActor
    func testHungWhoamiDoesNotBlockCaller() {
        let tracker = LoginTracker(refresher: AccountRefresher(runner: FakeRunner([.blockUntilCancelled]), locate: { "/bin/tainer" }))
        tracker.refreshInBackground()
        tracker.refreshInBackground()
        XCTAssertEqual(tracker.state, .unknown)
    }
}
