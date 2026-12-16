package storage

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	"github.com/grafana/tempo-operator/api/tempo/v1alpha1"
	"github.com/grafana/tempo-operator/internal/manifests/manifestutils"
)

func TestGetS3ParamsInsecure(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"endpoint":          []byte("http://minio:9000"),
			"bucket":            []byte("testbucket"),
			"access_key_id":     []byte("abc"),
			"access_key_secret": []byte("def"),
		},
	}

	s3, errs := getS3Params(storageSecret, nil, v1alpha1.CredentialModeStatic)

	require.Len(t, errs, 0)
	require.Equal(t, "minio:9000", s3.Endpoint)
	require.True(t, s3.Insecure)
	require.Equal(t, "testbucket", s3.Bucket)
}

func TestGetS3ParamsSecure(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"endpoint":          []byte("https://minio:9000"),
			"bucket":            []byte("testbucket"),
			"access_key_id":     []byte("abc"),
			"access_key_secret": []byte("def"),
		},
	}

	s3, errs := getS3Params(storageSecret, nil, v1alpha1.CredentialModeStatic)

	require.Len(t, errs, 0)
	require.Equal(t, "minio:9000", s3.Endpoint)
	require.False(t, s3.Insecure)
	require.Equal(t, "testbucket", s3.Bucket)
}

func TestGetS3Params_short_lived(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"bucket":   []byte("testbucket"),
			"role_arn": []byte("abc"),
			"region":   []byte("rrrr"),
		},
	}

	s3, errs := getS3Params(storageSecret, nil, v1alpha1.CredentialModeToken)

	require.Len(t, errs, 0)
	require.Equal(t, &manifestutils.S3{
		Bucket:  "testbucket",
		RoleARN: "abc",
		Region:  "rrrr",
	}, s3)
}

func TestGetS3Params_short_lived_invalid_bucket(t *testing.T) {
	// The bucket name of the short lived modes ends up in the resource ARN of the IAM policy
	// requested in the token-cco mode, therefore a name which could widen that policy must be
	// rejected.
	tests := []struct {
		name   string
		bucket string
	}{
		{name: "wildcard", bucket: "*"},
		{name: "wildcard suffix", bucket: "tracing-*"},
		{name: "single character wildcard", bucket: "tracing-?"},
		{name: "policy variable", bucket: "${aws:username}"},
		{name: "path separator", bucket: "testbucket/prefix"},
		{name: "uppercase", bucket: "TestBucket"},
		{name: "too short", bucket: "ab"},
		{name: "leading hyphen", bucket: "-testbucket"},
		{name: "adjacent periods", bucket: "test..bucket"},
		{name: "ip address", bucket: "192.168.0.1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, mode := range []v1alpha1.CredentialMode{v1alpha1.CredentialModeToken, v1alpha1.CredentialModeTokenCCO} {
				storageSecret := corev1.Secret{
					Data: map[string][]byte{
						"bucket":   []byte(tt.bucket),
						"region":   []byte("us-east-1"),
						"role_arn": []byte("arn:aws:iam::123456789012:role/test"),
					},
				}

				_, errs := getS3Params(storageSecret, nil, mode)

				require.Len(t, errs, 1)
				require.Contains(t, errs[0].Detail, "must be a valid S3 bucket name")
			}
		})
	}
}

func TestGetS3Params_short_lived_valid_bucket(t *testing.T) {
	tests := []string{
		"abc",
		"testbucket",
		"tracing-chainsaw-awscco-tempo-1234",
		"test.bucket.example",
		strings.Repeat("a", 63),
	}

	for _, bucket := range tests {
		t.Run(bucket, func(t *testing.T) {
			storageSecret := corev1.Secret{
				Data: map[string][]byte{
					"bucket": []byte(bucket),
					"region": []byte("us-east-1"),
				},
			}

			s3, errs := getS3Params(storageSecret, nil, v1alpha1.CredentialModeTokenCCO)

			require.Len(t, errs, 0)
			require.Equal(t, bucket, s3.Bucket)
		})
	}
}

func TestGetS3Params_static_keeps_lenient_bucket_validation(t *testing.T) {
	// S3 compatible storage does not necessarily follow the naming rules of AWS, the static
	// mode must keep accepting the names it accepted before.
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"bucket":            []byte("TestBucket"),
			"endpoint":          []byte("http://minio:9000"),
			"access_key_id":     []byte("id"),
			"access_key_secret": []byte("secret"),
		},
	}

	s3, errs := getS3Params(storageSecret, nil, v1alpha1.CredentialModeStatic)

	require.Len(t, errs, 0)
	require.Equal(t, "TestBucket", s3.Bucket)
}

func TestGetGCSParams_short_lived(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"bucketname":        []byte("testbucket"),
			"iam_sa":            []byte("abc"),
			"iam_sa_project_id": []byte("rrrr"),
			"key.json":          []byte("{\"type\": \"external_account\", \"credential_source\": {\"file\": \"/var/run/secrets/storage/serviceaccount/token\"}}"),
		},
	}
	gcs, errs := getGCSParams(storageSecret, nil, v1alpha1.CredentialModeToken)

	require.Len(t, errs, 0)
	require.Equal(t, &manifestutils.GCS{
		Bucket:            "testbucket",
		IAMServiceAccount: "abc",
		ProjectID:         "rrrr",
		Audience:          "openshift",
	}, gcs)
}

func TestGetGCSParams_long_lived(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"bucketname": []byte("testbucket"),
			"key.json":   []byte("creds"),
		},
	}

	gcs, errs := getGCSParams(storageSecret, nil, v1alpha1.CredentialModeStatic)

	require.Len(t, errs, 0)
	require.Equal(t, &manifestutils.GCS{
		Bucket: "testbucket",
	}, gcs)
}

func TestGetGCSParams_both_tokens(t *testing.T) {
	storageSecret := corev1.Secret{
		Data: map[string][]byte{
			"bucketname":        []byte("testbucket"),
			"key.json":          []byte("creds"),
			"iam_sa":            []byte("abc"),
			"iam_sa_project_id": []byte("rrrr"),
		},
	}

	_, errs := discoverGCSCredentialType(storageSecret, nil)
	require.Len(t, errs, 1)
}
