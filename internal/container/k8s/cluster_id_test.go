package k8s

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestClusterID(t *testing.T) {
	var node corev1.Node
	node.Status.NodeInfo.MachineID = "machine"
	clientset := fake.NewSimpleClientset(&corev1.Namespace{Name: "kube-system", UID: "cluster"})

	id, err := clusterID(t.Context(), clientset, node)
	require.NoError(t, err)
	assert.Equal(t, "cluster", id)

	var failure error
	clientset.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, failure })

	failure = apierrors.NewForbidden(corev1.Resource("namespaces"), "kube-system", nil)
	id, err = clusterID(t.Context(), clientset, node)
	require.NoError(t, err)
	assert.Equal(t, "machine", id, "a role from before this permission still starts")

	failure = errors.New("timeout")
	_, err = clusterID(t.Context(), clientset, node)
	assert.Error(t, err, "a hiccup must not give the cluster another name")
}
