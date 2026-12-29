import CoreGraphics
import Domain
import Testing
@testable import DesignSystem

@Suite("Components")
struct ComponentTests {
    let claude = ["Default", "Low", "Medium", "High", "Extra high", "Max"]

    @Test("the slider's stops sit evenly between the thumb's resting points at either end")
    func stopsSpanTheTrack() {
        #expect(EffortSlider.thumbX(0, count: 6, width: 276) == 12)
        #expect(EffortSlider.thumbX(5, count: 6, width: 276) == 264)
        #expect(abs(EffortSlider.thumbX(2, count: 6, width: 276) - 112.8) < 0.001)
    }

    @Test("labels too wide to share the track give way to the picked one and the ends clear of it")
    func labelsNeverOverlap() {
        let widths: [CGFloat] = [43, 24, 47, 27, 58, 24, 28, 58]
        func named(_ shown: Int, _ count: Int) -> [Int]? {
            EffortSlider.labelSets(shown: shown, count: count).first { stops in
                EffortSlider.labelRoom(stops.map { widths[$0] }, stops: stops, count: count) <= 268
            }
        }
        #expect(named(3, 6) == [0, 1, 2, 3, 4, 5])
        #expect(named(0, 8) == [0, 7])
        #expect(named(1, 8) == [1, 7])
        #expect(named(3, 8) == [0, 3, 7])
        #expect(named(6, 8) == [0, 6])
        #expect(named(7, 8) == [0, 7])
    }

    @Test("no two label choices are alike, whatever is picked of however many levels")
    func labelChoicesDiffer() {
        for count in 1...8 {
            for shown in 0..<count {
                let sets = EffortSlider.labelSets(shown: shown, count: count)
                #expect(Set(sets).count == sets.count)
                #expect(sets.allSatisfy { $0.contains(shown) })
            }
        }
    }

    @Test("a drag past either end of the track holds at the first or last stop")
    func dragClamps() {
        #expect(EffortSlider.position(atX: -40, count: 6, width: 276) == 0)
        #expect(EffortSlider.position(atX: 400, count: 6, width: 276) == 5)
        #expect(EffortSlider.position(atX: EffortSlider.thumbX(3, count: 6, width: 276), count: 6, width: 276) == 3)
    }

    @Test("each level takes its colour by name, and Default shares Low's slate")
    func levelsColourByName() {
        #expect(EffortSlider.levelColor("High", index: 3, count: 6) == 0x8497F4)
        #expect(EffortSlider.levelColor("xhigh", index: 4, count: 6) == 0xA294EF)
        #expect(EffortSlider.levelColor("Default", index: 0, count: 6) == EffortSlider.levelColor("low", index: 1, count: 6))
    }

    @Test("an unnamed level takes the colour of its place on the scale")
    func unnamedLevelsFollowTheirPlace() {
        #expect(EffortSlider.levelColor("turbo", index: 2, count: 3) == 0xBB9FEB)
        #expect(EffortSlider.levelColor("eco", index: 0, count: 3) == 0x70859C)
    }

    @Test("mid-drag the fill blends the two levels around the thumb")
    func dragBlends() {
        #expect(EffortSlider.color(at: 3, levels: claude) == 0x8497F4)
        #expect(EffortSlider.color(at: 3.5, levels: claude) == 0x9396F2)
        #expect(EffortSlider.color(at: 5, levels: claude) == 0xBB9FEB)
    }

    @Test("the fill's lighter end is its colour mixed 17% toward white")
    func lighterEnd() {
        #expect(EffortSlider.lighter(0x000000) == 0x2B2B2B)
        #expect(EffortSlider.lighter(0xFFFFFF) == 0xFFFFFF)
    }

    @Test("the pair button takes taps only while ready or after a failure, and turns secondary once done")
    func pairButtonStates() {
        #expect(ProgressButton.taps(.ready("Pair")))
        #expect(ProgressButton.taps(.failed("Try again")))
        #expect(!ProgressButton.taps(.waiting))
        #expect(!ProgressButton.taps(.done("Paired")))
        #expect(ProgressButton.kind(.done("Paired")) == .secondary)
        #expect(ProgressButton.kind(.ready("Pair")) == .primary)
    }

    @Test("each access level has its own icon, and Full's is the one that warns")
    func accessIcons() {
        let icons = AccessPill.choices(launching: true).map { AccessMenu.icon($0.value) }
        #expect(Set(icons).count == icons.count)
        #expect(AccessMenu.icon("full") == .shieldBolt)
    }

    @MainActor @Test("a link button is accent text with no fill or border, and the primary is light on dark")
    func linkButtonIsBareText() {
        let link = ActionButtonStyle.colors(.link)
        #expect(link.text == Palette.accent && link.fill.dark & 0xFF == 0 && link.line == nil)
        #expect(ActionButtonStyle.colors(.primary).fill.dark == 0xF3F3F0FF)
    }
}
