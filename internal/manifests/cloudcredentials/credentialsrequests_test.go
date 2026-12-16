package cloudcredentials

import (
	"fmt"
	"os"
	"testing"

	cloudcredentialv1 "github.com/openshift/cloud-credential-operator/pkg/apis/cloudcredential/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/grafana/tempo-operator/api/tempo/v1alpha1"
	"github.com/grafana/tempo-operator/internal/manifests/manifestutils"
)

func TestBuildCredentialsRequest_CreateForTempoStack(t *testing.T) {
	stack := v1alpha1.TempoStack{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "test-ns",
		},
		Spec: v1alpha1.TempoStackSpec{
			ServiceAccount: "test-service-account",
		},
	}
	err := os.Setenv("ROLEARN", "test-rolearn")
	require.NoError(t, err)

	credReqs, err := BuildCredentialsRequest(&stack, stack.Spec.ServiceAccount, "test-bucket", &manifestutils.TokenCCOAuthConfig{
		AWS: &manifestutils.TokenCCOAWSEnvironment{
			RoleARN: "test-rolearn",
		},
	})

	credReq := credReqs[0].(*cloudcredentialv1.CredentialsRequest)

	require.NoError(t, err)
	require.NotNil(t, credReq)

	require.Equal(t, stack.Namespace, credReq.Spec.SecretRef.Namespace)
	require.Len(t, credReq.Spec.ServiceAccountNames, 1)
	require.Equal(t, stack.Spec.ServiceAccount, credReq.Spec.ServiceAccountNames[0])
	require.Equal(t, stack.Name, credReq.Name)
	require.Equal(t, fmt.Sprintf("%s-managed-credentials", stack.Name), credReq.Spec.SecretRef.Name)
}

func TestBuildCredentialsRequest_NoEnvConfigured(t *testing.T) {
	stack := v1alpha1.TempoStack{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "test-ns",
		},
		Spec: v1alpha1.TempoStackSpec{
			ServiceAccount: "test-service-account",
		},
	}

	cco, err := BuildCredentialsRequest(&stack, stack.Spec.ServiceAccount, "test-bucket", &manifestutils.TokenCCOAuthConfig{})

	require.Error(t, err)
	assert.Equal(t, 0, len(cco))
}

func TestBuildCredentialsRequest_BucketScopedPolicy(t *testing.T) {
	stack := v1alpha1.TempoStack{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "test-ns",
		},
		Spec: v1alpha1.TempoStackSpec{
			ServiceAccount: "test-service-account",
		},
	}

	credReqs, err := BuildCredentialsRequest(&stack, stack.Spec.ServiceAccount, "test-bucket", &manifestutils.TokenCCOAuthConfig{
		AWS: &manifestutils.TokenCCOAWSEnvironment{
			RoleARN: "test-rolearn",
		},
	})
	require.NoError(t, err)

	credReq := credReqs[0].(*cloudcredentialv1.CredentialsRequest)
	decoded := &cloudcredentialv1.AWSProviderSpec{}
	require.NoError(t, cloudcredentialv1.Codec.DecodeProviderSpec(credReq.Spec.ProviderSpec, decoded))

	// The documented actions are granted on the objects within the bucket and on the
	// bucket itself, which the CCO API can only express as two statement entries.
	expectedActions := []string{"s3:PutObject", "s3:GetObject", "s3:ListBucket", "s3:DeleteObject", "s3:GetObjectTagging", "s3:PutObjectTagging"}
	require.Len(t, decoded.StatementEntries, 2)
	assert.Equal(t, expectedActions, decoded.StatementEntries[0].Action)
	assert.Equal(t, "arn:aws:s3:::test-bucket/*", decoded.StatementEntries[0].Resource)
	assert.Equal(t, expectedActions, decoded.StatementEntries[1].Action)
	assert.Equal(t, "arn:aws:s3:::test-bucket", decoded.StatementEntries[1].Resource)
	require.Equal(t, "test-rolearn", decoded.STSIAMRoleARN)
}

func TestBuildCredentialsRequest_InvalidBucket(t *testing.T) {
	// The bucket is interpolated into the resource ARN of the requested IAM policy, a name
	// which is not a valid bucket name could widen it beyond the bucket of the instance.
	tests := []struct {
		name   string
		bucket string
	}{
		{name: "empty", bucket: ""},
		{name: "wildcard", bucket: "*"},
		{name: "wildcard suffix", bucket: "tracing-*"},
		{name: "single character wildcard", bucket: "tracing-?"},
		{name: "policy variable", bucket: "${aws:username}"},
		{name: "path separator", bucket: "test-bucket/prefix"},
		{name: "uppercase", bucket: "TestBucket"},
	}

	stack := v1alpha1.TempoStack{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "test-ns",
		},
		Spec: v1alpha1.TempoStackSpec{
			ServiceAccount: "test-service-account",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cco, err := BuildCredentialsRequest(&stack, stack.Spec.ServiceAccount, tt.bucket, &manifestutils.TokenCCOAuthConfig{
				AWS: &manifestutils.TokenCCOAWSEnvironment{
					RoleARN: "test-rolearn",
				},
			})

			require.Error(t, err)
			assert.Empty(t, cco)
		})
	}
}
