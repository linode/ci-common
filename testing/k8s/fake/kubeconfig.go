package fake

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"sync"
	"time"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// NewKubeconfig returns a fake kubeconfig with a self-signed CA.
// The kubeconfig is generated once and cached for subsequent calls.
// It is currently not used to generate a rest.Config for fake clusters, but may be in the future.
// For now, it can be used in tests where a kubeconfig is needed.
func NewKubeconfig() *clientcmdapi.Config {
	return fakeKubeconfig()
}

var fakeKubeconfig = sync.OnceValue(func() *clientcmdapi.Config {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "fake-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}

	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})

	config := clientcmdapi.NewConfig()

	config.Clusters["cluster"] = &clientcmdapi.Cluster{
		Server:                   "https://fake-cluster.local:6443",
		CertificateAuthorityData: ca,
	}

	config.AuthInfos["user"] = &clientcmdapi.AuthInfo{}

	config.Contexts["context"] = &clientcmdapi.Context{
		Cluster:  "cluster",
		AuthInfo: "user",
	}

	config.CurrentContext = "context"

	return config
})
