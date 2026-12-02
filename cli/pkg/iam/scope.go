package iam

// ARNOptions carries the deployment-wide context ARN scoping needs that a
// static scan can't infer (see edition.IAMScoper). Empty AccountID / Region
// become "*" segments.
type ARNOptions struct {
	AccountID string
	Region    string
	Partition string // "" => "aws"
	// IAMParentPaths maps "role:<name>" / "user:<name>" / "group:<name>"
	// to that role/user/group's declared IAM path, for every one the ARN scoper
	// found elsewhere in the same scan.
	// A static, credential-free scan has no other way to learn a child
	// resource's real path than finding its parent declared alongside it.
	IAMParentPaths map[string]string
}
