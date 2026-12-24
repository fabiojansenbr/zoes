@testable import ZoesUpdate
import CoreGraphics
import XCTest

final class PlacementTests: XCTestCase {
    func window(_ pid: pid_t, _ frame: CGRect, layer: Int = 0) -> [CFString: Any] {
        [kCGWindowOwnerPID: pid, kCGWindowLayer: layer, kCGWindowBounds: frame.dictionaryRepresentation]
    }

    func testTheCoverGoesOverZoesLargestWindowFlippedToAppKit() {
        let list = [
            window(1, CGRect(x: 0, y: 0, width: 1800, height: 1169)),
            window(7, CGRect(x: 0, y: 0, width: 1800, height: 39), layer: 25),
            window(7, CGRect(x: 300, y: 300, width: 400, height: 200)),
            window(7, CGRect(x: 91, y: 102, width: 1552, height: 938)),
        ]
        XCTAssertEqual(Placement.largestWindow(of: [7], in: list, screenHeight: 1169), CGRect(x: 91, y: 129, width: 1552, height: 938))
        XCTAssertNil(Placement.largestWindow(of: [8], in: list, screenHeight: 1169))
    }

    func testAWindowStillGrowingIntoPlaceIsNotFollowed() {
        let growing = CGRect(x: 154, y: 121, width: 1530, height: 926), placed = CGRect(x: 143, y: 115, width: 1552, height: 938)
        var placement = Placement()
        XCTAssertNil(placement.observe(growing))
        XCTAssertNil(placement.observe(placed))
        XCTAssertEqual(placement.observe(placed), placed)
        XCTAssertNil(placement.observe(nil))
    }
}
