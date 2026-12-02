use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, WebPkiSupportedAlgorithms, ring, verify_tls13_signature};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{CertificateError, ClientConfig, DigitallySignedStruct, Error, SignatureScheme};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

#[derive(Debug)]
pub(crate) struct Pinned {
    spki: Vec<u8>,
    algorithms: WebPkiSupportedAlgorithms,
    mismatch: AtomicBool,
}

impl Pinned {
    pub(crate) fn mismatched(&self) -> bool {
        self.mismatch.load(Ordering::Relaxed)
    }
}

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

#[cfg(test)]
mod tests {
    use super::*;
    use rcgen::{CertificateParams, KeyPair, PublicKeyData};
    use rustls::pki_types::PrivateKeyDer;
    use rustls::server::{ClientHello, ResolvesServerCert};
    use rustls::sign::CertifiedKey;
    use rustls::{ClientConnection, ServerConfig, ServerConnection};

    fn cert(key: &KeyPair) -> CertificateDer<'static> {
        CertificateParams::new(Vec::<String>::new()).unwrap().self_signed(key).unwrap().der().clone()
    }

    #[derive(Debug)]
    struct Presents(Arc<CertifiedKey>);

    impl ResolvesServerCert for Presents {
        fn resolve(&self, _: ClientHello<'_>) -> Option<Arc<CertifiedKey>> {
            Some(self.0.clone())
        }
    }

    fn handshake(pinned: &KeyPair, shown: &KeyPair, signer: &KeyPair) -> (Result<(), Error>, bool) {
        let provider = Arc::new(ring::default_provider());
        let signing = provider.key_provider.load_private_key(PrivateKeyDer::Pkcs8(signer.serialize_der().into())).unwrap();
        let server = ServerConfig::builder_with_provider(provider)
            .with_protocol_versions(&[&rustls::version::TLS13])
            .unwrap()
            .with_no_client_auth()
            .with_cert_resolver(Arc::new(Presents(Arc::new(CertifiedKey::new(vec![cert(shown)], signing)))));
        let mut server = ServerConnection::new(Arc::new(server)).unwrap();
        let (config, verifier) = config(&pinned.subject_public_key_info()).unwrap();
        let mut client = ClientConnection::new(config, ServerName::try_from("machine").unwrap()).unwrap();
        let result = (|| {
            while client.is_handshaking() {
                let mut wire = Vec::new();
                client.write_tls(&mut wire).unwrap();
                server.read_tls(&mut wire.as_slice()).unwrap();
                server.process_new_packets()?;
                wire.clear();
                server.write_tls(&mut wire).unwrap();
                client.read_tls(&mut wire.as_slice()).unwrap();
                client.process_new_packets()?;
            }
            Ok(())
        })();
        (result, verifier.mismatched())
    }

    #[test]
    fn a_certificate_whose_key_isnt_the_pinned_one_is_refused() {
        let (machine, other) = (KeyPair::generate().unwrap(), KeyPair::generate().unwrap());
        let (_, verifier) = config(&machine.subject_public_key_info()).unwrap();
        let name = ServerName::try_from("machine").unwrap();
        assert!(verifier.verify_server_cert(&cert(&machine), &[], &name, &[], UnixTime::now()).is_ok());
        assert!(!verifier.mismatched());
        assert_eq!(
            verifier.verify_server_cert(&cert(&other), &[], &name, &[], UnixTime::now()).err(),
            Some(Error::InvalidCertificate(CertificateError::ApplicationVerificationFailure))
        );
        assert!(verifier.mismatched());
    }

    #[test]
    fn the_machines_certificate_signed_for_by_another_key_is_refused() {
        let (machine, other) = (KeyPair::generate().unwrap(), KeyPair::generate().unwrap());
        assert_eq!(handshake(&machine, &machine, &machine), (Ok(()), false), "the machine itself gets through");
        let (result, mismatched) = handshake(&machine, &machine, &other);
        assert_eq!(result, Err(Error::InvalidCertificate(CertificateError::BadSignature)));
        assert!(!mismatched, "the key shown was the machine's; the signature wasn't");
    }
}
