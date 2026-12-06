import Testing
@testable import ChatModel

@Test("a folded prompt reads its line breaks as spaces")
func aFoldedPromptReadsLineBreaksAsSpaces() {
    #expect(PromptText.oneLine("Fix these:\n1) filter\n\n  2) sort ") == "Fix these: 1) filter 2) sort")
}

@Test("a prompt lists its images under its text")
func aPromptListsItsImages() {
    let block = "# Attached images\n\n- /h/attachments/a.png\n- /h/attachments/b.png"
    let images = ["/h/attachments/a.png", "/h/attachments/b.png"]
    #expect(prompt(" Fix CI ", images: images) == "Fix CI\n\n\(block)")
    #expect(prompt("", images: images) == block)
    #expect(prompt(" Fix CI ", images: []) == "Fix CI")
}

@Test("a sent prompt splits back into its text and image paths")
func aSentPromptSplitsBack() {
    let images = ["/h/a.png", "/h/b c.png"]
    #expect(splitImages(prompt("Fix CI", images: images)) == ("Fix CI", images))
    #expect(splitImages(prompt("", images: images)) == ("", images))
    #expect(splitImages("Fix CI") == ("Fix CI", []))
    let typed = "Explain\n\n# Attached images\n\nthis heading"
    #expect(splitImages(typed) == (typed, []))
}
