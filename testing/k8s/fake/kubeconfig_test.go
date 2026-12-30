package fake_test

import (
	"testing"

	"github.com/linode/ci-common/testing/k8s/fake"
)

func TestNewKubeconfig(t *testing.T) {
	cfg1 := fake.NewKubeconfig()
	cfg2 := fake.NewKubeconfig()

	if cfg1 != cfg2 {
		t.Errorf("Expected the same kubeconfig, got different ones")
	}
}
