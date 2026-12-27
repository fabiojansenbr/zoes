import Testing
@testable import Wire

@Test("a machine the Mac can't reach has no hostId")
func machineList() throws {
    guard case .machineList(let list) = try ServerFrame.decode(Golden.data("server", "machine_list.json")).message else {
        Issue.record("not machine.list")
        return
    }
    #expect(list.machines == [
        Machine(id: "build-box", name: "build-box", hostId: "3fa9c1d2e5f60718", online: true, tailnet: true, projects: 3),
        Machine(id: "old-nas", name: "old-nas", online: false, tailnet: false, projects: 0),
    ])
}
