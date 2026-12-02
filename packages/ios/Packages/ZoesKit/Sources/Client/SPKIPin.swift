import Foundation

/// A cloud machine's TLS certificate is self-signed from its machine key, so the phone trusts it only when the
/// certificate's SubjectPublicKeyInfo is byte for byte the `publicKey` the `api` lists (base64 DER).
public enum SPKIPin {
    public static func matches(certificate der: Data, pin: String) -> Bool {
        guard let want = Data(base64Encoded: pin), !want.isEmpty, let got = publicKeyInfo(certificate: der) else { return false }
        return got == want
    }

    /// The SubjectPublicKeyInfo of an X.509 certificate in DER, read by walking `tbsCertificate` to its seventh field.
    public static func publicKeyInfo(certificate der: Data) -> Data? {
        let bytes = [UInt8](der)
        guard let cert = element(bytes, at: 0, tag: 0x30), cert.end == bytes.count,
            let tbs = element(bytes, at: cert.content, tag: 0x30)
        else { return nil }
        var at = tbs.content
        if let version = element(bytes, at: at, tag: 0xA0) { at = version.end }
        // serialNumber, signature, issuer, validity, subject.
        for tag: UInt8 in [0x02, 0x30, 0x30, 0x30, 0x30] {
            guard let field = element(bytes, at: at, tag: tag), field.end <= tbs.end else { return nil }
            at = field.end
        }
        guard let spki = element(bytes, at: at, tag: 0x30), spki.end <= tbs.end else { return nil }
        return Data(bytes[spki.start..<spki.end])
    }

    /// One DER element with this tag at `at`: where it starts, where its content starts, and where it ends.
    private static func element(_ b: [UInt8], at: Int, tag: UInt8) -> (start: Int, content: Int, end: Int)? {
        guard at + 2 <= b.count, b[at] == tag else { return nil }
        var length = Int(b[at + 1])
        var content = at + 2
        if length & 0x80 != 0 {
            let count = length & 0x7F
            guard (1...4).contains(count), content + count <= b.count else { return nil }
            length = b[content..<content + count].reduce(0) { $0 << 8 | Int($1) }
            content += count
        }
        guard content + length <= b.count else { return nil }
        return (at, content, content + length)
    }
}
