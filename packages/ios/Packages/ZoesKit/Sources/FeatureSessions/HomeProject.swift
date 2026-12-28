import Stores

/// A project as Home lists it: one checkout, or each machine's checkout of one repository.
@MainActor
struct HomeProject {
    struct Checkout {
        let source: HomeSource
        let section: HomeList.Section

        var key: HomeSection.Key { .project(machine: source.host.id, path: section.id) }
    }

    private(set) var checkouts: [Checkout]

    var key: HomeSection.Key { checkouts[0].key }
    var name: String { checkouts[0].section.name }

    /// As the desktop's `project/src/merged.rs`, without its merges by hand: two clones on one machine stay two projects.
    static func merge(_ sources: [HomeSource]) -> [Self] {
        var projects: [Self] = []
        for source in sources {
            for section in source.built.sections {
                let checkout = Checkout(source: source, section: section)
                let home = projects.firstIndex { project in
                    section.repo != nil && project.checkouts[0].section.repo == section.repo
                        && !project.checkouts.contains { $0.source.host === source.host }
                }
                if let home { projects[home].checkouts.append(checkout) } else { projects.append(Self(checkouts: [checkout])) }
            }
        }
        return projects
    }

    func holds(_ scope: Scope) -> Bool {
        guard case .project(let path, let machine) = scope else { return false }
        return checkouts.contains { $0.section.id == path && (machine == nil || machine == $0.source.host.id) }
    }

    func startingPoint(preferring current: HostModel, canStart: (HostModel) -> Bool) -> Checkout {
        let ordered = checkouts.filter { $0.source.host === current } + checkouts.filter { $0.source.host !== current }
        return ordered.first { canStart($0.source.host) } ?? ordered[0]
    }
}
