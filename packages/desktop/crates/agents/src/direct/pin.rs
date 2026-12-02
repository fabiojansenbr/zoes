//! TLS to a cloud machine: no CA and no name, only the machine's own public key (decision 14).

use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, WebPkiSupportedAlgorithms, ring, verify_tls13_signature};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{CertificateError, ClientConfig, DigitallySignedStruct, Error, SignatureScheme};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

/// Accepts a certificate only when its SubjectPublicKeyInfo is `spki`, and a handshake only when that key signed it.
#[derive(Debug)]
pub(crate) struct Pinned {
    spki: Vec<u8>,
    algorithms: WebPkiSupportedAlgorithms,
    mismatch: AtomicBool,
}

impl Pinned {
    /// Whether a handshake failed because the certificate's key wasn't the machine's.
    pub(crate) fn mismatched(&self) -> bool {
        self.mismatch.load(Ordering::Relaxed)
    }
}

/// A TLS 1.3 client that trusts `spki` alone, and the verifier that says why a handshake failed.
pub(crate) fn config(spki: &[u8]) -> Result<(Arc<ClientConfig>, Arc<Pinned>), Error> {
    let provider = Arc::new(ring::default_provider());
    let pinned = Arc::new(Pinned { spki: spki.to_vec(), algorithms: provider.signature_verification_algorithms, mismatch: AtomicBool::new(false) });
    let config = ClientConfig::builder_with_provider(Arc::<CryptoProvider>::clone(&provider))
        .with_protocol_versions(&[&rustls::version::TLS13])?
        .dangerous()
        .with_custom_certificate_verifier(pinned.clone())
        .with_no_client_auth();
    Ok((Arc::new(config), pinned))
}

impl ServerCertVerifier for Pinned {
    fn verify_server_cert(
        &self,
        cert: &CertificateDer<'_>,
        _: &[CertificateDer<'_>],
        _: &ServerName<'_>,
        _: &[u8],
        _: UnixTime,
    ) -> Result<ServerCertVerified, Error> {
        let parsed = webpki::EndEntityCert::try_from(cert).map_err(|_| Error::InvalidCertificate(CertificateError::BadEncoding))?;
        if parsed.subject_public_key_info().as_ref() != self.spki.as_slice() {
            self.mismatch.store(true, Ordering::Relaxed);
            return Err(Error::InvalidCertificate(CertificateError::ApplicationVerificationFailure));
        }
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(&self, _: &[u8], _: &CertificateDer<'_>, _: &DigitallySignedStruct) -> Result<HandshakeSignatureValid, Error> {
        Err(Error::General("TLS 1.2 is not offered".into()))
    }

    /// The key that passed `verify_server_cert` must have signed the handshake, or anyone could replay the machine's public certificate.
    fn verify_tls13_signature(&self, message: &[u8], cert: &CertificateDer<'_>, dss: &DigitallySignedStruct) -> Result<HandshakeSignatureValid, Error> {
        verify_tls13_signature(message, cert, dss, &self.algorithms)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.algorithms.supported_schemes()
    }
}
