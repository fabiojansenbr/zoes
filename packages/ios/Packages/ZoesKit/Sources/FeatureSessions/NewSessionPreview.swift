import Stores
import Wire

/// What the gallery sets that the host can't hold.
struct NewSessionPreview {
    var branches: BranchList?
    var provider: ProviderId?
    var model: String?
    var effort: String?
    var creation: Creation?
}
