package storage

import (
	"net/url"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/grafana/tempo-operator/api/tempo/v1alpha1"
	"github.com/grafana/tempo-operator/internal/manifests/manifestutils"
)

var s3ShortLivedFields = []string{
	"bucket",
	"region",
	"role_arn",
}

var s3CCOShortLivedFields = []string{
	"bucket",
	"region",
}

var s3LongLivedFields = []string{
	"bucket",
	"endpoint",
	"access_key_id",
	"access_key_secret",
}

func discoverS3CredentialType(storageSecret corev1.Secret, path *field.Path) (v1alpha1.CredentialMode, field.ErrorList) {

	var isShortLived bool
	for _, v := range s3ShortLivedFields[1:] {
		_, ok := storageSecret.Data[v]
		if ok {
			isShortLived = true
		}
	}
	var isLongLived bool
	for _, v := range s3LongLivedFields[1:] {
		_, ok := storageSecret.Data[v]
		if ok {
			isLongLived = true
		}
	}

	if isShortLived && isLongLived {
		return "", field.ErrorList{field.Invalid(
			path,
			storageSecret.Name,
			"storage secret contains fields for long lived and short lived configuration",
		)}
	}
	if isShortLived {
		return v1alpha1.CredentialModeToken, nil
	}

	return v1alpha1.CredentialModeStatic, nil

}

func validateS3Secret(storageSecret corev1.Secret, path *field.Path, credentialMode v1alpha1.CredentialMode) field.ErrorList {
	switch credentialMode {
	case v1alpha1.CredentialModeStatic:
		var allErrs field.ErrorList
		allErrs = append(allErrs, ensureNotEmpty(storageSecret, s3LongLivedFields, path)...)
		if endpoint, ok := storageSecret.Data["endpoint"]; ok {
			u, err := url.ParseRequestURI(string(endpoint))

			// ParseRequestURI also accepts absolute paths, therefore we need to check if the URL scheme is set
			if err != nil || u.Scheme == "" {
				allErrs = append(allErrs, field.Invalid(
					path,
					storageSecret.Name,
					"\"endpoint\" field of storage secret must be a valid URL",
				))
			}
		}
		return allErrs
	case v1alpha1.CredentialModeToken:
		var allErrs field.ErrorList
		allErrs = append(allErrs, ensureNotEmpty(storageSecret, s3ShortLivedFields, path)...)
		allErrs = append(allErrs, validateS3BucketName(storageSecret, path)...)
		return allErrs
	case v1alpha1.CredentialModeTokenCCO:
		var allErrs field.ErrorList
		allErrs = append(allErrs, ensureNotEmpty(storageSecret, s3CCOShortLivedFields, path)...)
		allErrs = append(allErrs, validateS3BucketName(storageSecret, path)...)
		return allErrs
	}

	return field.ErrorList{}
}

func getS3Params(storageSecret corev1.Secret, path *field.Path, mode v1alpha1.CredentialMode) (*manifestutils.S3, field.ErrorList) {

	errs := validateS3Secret(storageSecret, path, mode)
	if len(errs) != 0 {
		return nil, errs
	}

	if mode == v1alpha1.CredentialModeStatic {
		endpoint := string(storageSecret.Data["endpoint"])
		insecure := !strings.HasPrefix(endpoint, "https://")
		endpoint = strings.TrimPrefix(endpoint, "https://")
		endpoint = strings.TrimPrefix(endpoint, "http://")
		return &manifestutils.S3{
			Insecure: insecure,
			Endpoint: endpoint,
			Bucket:   string(storageSecret.Data["bucket"]),
		}, nil
	}

	if mode == v1alpha1.CredentialModeToken {
		return &manifestutils.S3{
			Bucket:  string(storageSecret.Data["bucket"]),
			RoleARN: string(storageSecret.Data["role_arn"]),
			Region:  string(storageSecret.Data["region"]),
		}, nil
	}

	return &manifestutils.S3{
		Bucket: string(storageSecret.Data["bucket"]),
		Region: string(storageSecret.Data["region"]),
	}, nil
}

// validateS3BucketName ensures the "bucket" field of a storage secret holding short lived
// credentials is a valid AWS S3 bucket name.
//
// Besides catching a typo early, this guarantees the bucket name cannot widen the IAM policy it
// ends up in: in the token-cco credential mode the operator interpolates it into the resource ARN
// of the CredentialsRequest, where a name such as "*" would request permissions on every bucket
// of the AWS account.
//
// Only the short lived credential modes are checked, they are AWS by definition. The static mode
// keeps its more lenient validation, it is also used with S3 compatible storage which does not
// necessarily follow the naming rules of AWS.
func validateS3BucketName(storageSecret corev1.Secret, path *field.Path) field.ErrorList {
	bucket, ok := storageSecret.Data["bucket"]
	// An absent or empty bucket is reported by ensureNotEmpty.
	if !ok || len(bucket) == 0 {
		return nil
	}

	if !manifestutils.IsValidS3BucketName(string(bucket)) {
		return field.ErrorList{field.Invalid(
			path,
			storageSecret.Name,
			"\"bucket\" field of storage secret must be a valid S3 bucket name: 3 to 63 lowercase letters, digits, dots and hyphens, starting and ending with a letter or a digit",
		)}
	}

	return nil
}
