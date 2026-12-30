package testenv

const (
	// EnvTestBinaryAssetsPathEnv is the environment variable containing a relative path
	// to the directory with the kube-apiserver, etcd, and kubectl binaries for EnvTest.
	// If not set, the following standard envtest environment variables are honored:
	// * KUBEBUILDER_ASSETS
	// * TEST_ASSET_KUBE_APISERVER
	// * TEST_ASSET_ETCD
	// * TEST_ASSET_KUBECTL
	// See https://book.kubebuilder.io/reference/envtest.html#environment-variables.
	EnvTestBinaryAssetsPathEnv = "ENVTEST_BINARY_ASSETS_PATH"

	// EnvTestCRDInstallPathsEnv is the environment variable containing comma-separated
	// relative paths from project root to CRD manifests to apply when running
	// EnvTest with CRDs.
	EnvTestCRDInstallPathsEnv = "ENVTEST_CRD_INSTALL_PATHS"

	// EnvTestWebhookInstallPathsEnv is the environment variable containing comma-separated
	// relative paths from project root to webhook manifests to apply when running
	// EnvTest with webhooks.
	EnvTestWebhookInstallPathsEnv = "ENVTEST_WEBHOOK_INSTALL_PATHS"
)
