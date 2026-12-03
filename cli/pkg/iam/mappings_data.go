package iam

// DataSourceRead is what Terraform needs to READ one data source: the IAM
// actions behind every AWS API call the AWS provider makes in that data
// source's read path (tag reads included), and where that was verified.
type DataSourceRead struct {
	// Actions may be empty: some data sources are computed locally by the
	// provider and call no AWS API at all (verified, not assumed).
	Actions []string
	// Source is the provider file(s) the calls were read from.
	Source string
}

// DataSourceMappings maps a Terraform data source type to its read
// permissions. Terraform reads every data source on each plan and apply, so a
// deployer policy without these fails before it creates anything.
//
// Kept apart from Mappings on purpose: a data source can call different APIs
// than the managed resource of the same name, so a resource's Read set is
// never reused here. Every entry was read in hashicorp/terraform-provider-aws
// (internal/service/<service>/..._data_source.go and the finders it calls);
// a data source not listed is reported as unmapped ("data.<type>"), never
// guessed.
//
// Verified 2026-12-02 against terraform-provider-aws main @ 8859399f, and
// every action checked to exist in the AWS Service Authorization dataset
// (iann0036/iam-dataset aws/iam_definition.json, same day). Every
// call the read path can make is included -- also the ones a given argument
// enables (e.g. ListPolicies only without `arn`) and the ones whose error the
// provider ignores -- so a plan never stops on a missing permission. Tag reads
// are included only where the provider really calls a tag API (a data source
// whose describe response already carries the tags makes no extra call).
// Permissions that AWS's docs mention but the provider never calls itself
// (kms:Decrypt on a secret's customer-managed key) are not added.
var DataSourceMappings = map[string]DataSourceRead{
	"aws_ami":                              {Actions: []string{"ec2:DescribeImages", "ec2:GetInstanceUefiData"}, Source: "internal/service/ec2/ec2_ami_data_source.go"},
	"aws_availability_zones":               {Actions: []string{"ec2:DescribeAvailabilityZones"}, Source: "internal/service/ec2/ec2_availability_zones_data_source.go"},
	"aws_availability_zone":                {Actions: []string{"ec2:DescribeAvailabilityZones"}, Source: "internal/service/ec2/ec2_availability_zone_data_source.go"},
	"aws_vpc":                              {Actions: []string{"ec2:DescribeRouteTables", "ec2:DescribeVpcAttribute", "ec2:DescribeVpcs"}, Source: "internal/service/ec2/vpc_data_source.go"},
	"aws_region":                           {Actions: nil, Source: "internal/service/meta/region_data_source.go (no API call)"},
	"aws_caller_identity":                  {Actions: nil, Source: "internal/service/sts/caller_identity_data_source.go (sts:GetCallerIdentity, which AWS allows without any IAM permission)"},
	"aws_partition":                        {Actions: nil, Source: "internal/service/meta/partition_data_source.go (no API call)"},
	"aws_iam_policy_document":              {Actions: nil, Source: "internal/service/iam/policy_document_data_source.go (no API call)"},
	"aws_default_tags":                     {Actions: nil, Source: "internal/service/meta/default_tags_data_source.go (no API call)"},
	"aws_subnet":                           {Actions: []string{"ec2:DescribeSubnets"}, Source: "internal/service/ec2/vpc_subnet_data_source.go"},
	"aws_subnets":                          {Actions: []string{"ec2:DescribeSubnets"}, Source: "internal/service/ec2/vpc_subnets_data_source.go"},
	"aws_security_group":                   {Actions: []string{"ec2:DescribeSecurityGroups"}, Source: "internal/service/ec2/vpc_security_group_data_source.go"},
	"aws_iam_role":                         {Actions: []string{"iam:GetRole"}, Source: "internal/service/iam/role_data_source.go"},
	"aws_iam_policy":                       {Actions: []string{"iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicies"}, Source: "internal/service/iam/policy_data_source.go"},
	"aws_iam_session_context":              {Actions: []string{"iam:GetRole"}, Source: "internal/service/iam/session_context_data_source.go"},
	"aws_route53_zone":                     {Actions: []string{"route53:GetHostedZone", "route53:ListHostedZones", "route53:ListResourceRecordSets", "route53:ListTagsForResource"}, Source: "internal/service/route53/zone_data_source.go"},
	"aws_acm_certificate":                  {Actions: []string{"acm:DescribeCertificate", "acm:GetCertificate", "acm:ListCertificates", "acm:ListTagsForCertificate"}, Source: "internal/service/acm/certificate_data_source.go"},
	"aws_ssm_parameter":                    {Actions: []string{"ssm:GetParameter"}, Source: "internal/service/ssm/parameter_data_source.go"},
	"aws_secretsmanager_secret":            {Actions: []string{"secretsmanager:DescribeSecret", "secretsmanager:GetResourcePolicy"}, Source: "internal/service/secretsmanager/secret_data_source.go"},
	"aws_secretsmanager_secret_version":    {Actions: []string{"secretsmanager:GetSecretValue"}, Source: "internal/service/secretsmanager/secret_version_data_source.go"},
	"aws_kms_key":                          {Actions: []string{"kms:DescribeKey"}, Source: "internal/service/kms/key_data_source.go"},
	"aws_kms_alias":                        {Actions: []string{"kms:DescribeKey", "kms:ListAliases"}, Source: "internal/service/kms/alias_data_source.go"},
	"aws_s3_bucket":                        {Actions: []string{"s3:GetBucketWebsite", "s3:ListBucket"}, Source: "internal/service/s3/bucket_data_source.go (HeadBucket = s3:ListBucket)"},
	"aws_ecr_repository":                   {Actions: []string{"ecr:DescribeImages", "ecr:DescribeRepositories", "ecr:ListTagsForResource"}, Source: "internal/service/ecr/repository_data_source.go"},
	"aws_ecr_image":                        {Actions: []string{"ecr:DescribeImages", "ecr:DescribeRepositories"}, Source: "internal/service/ecr/image_data_source.go"},
	"aws_eks_cluster":                      {Actions: []string{"eks:DescribeCluster"}, Source: "internal/service/eks/cluster_data_source.go"},
	"aws_eks_cluster_auth":                 {Actions: nil, Source: "internal/service/eks/cluster_auth_data_source.go (presigns sts:GetCallerIdentity locally, no API call)"},
	"aws_lb":                               {Actions: []string{"elasticloadbalancing:DescribeLoadBalancerAttributes", "elasticloadbalancing:DescribeLoadBalancers", "elasticloadbalancing:DescribeTags"}, Source: "internal/service/elbv2/load_balancer_data_source.go"},
	"aws_alb":                              {Actions: []string{"elasticloadbalancing:DescribeLoadBalancerAttributes", "elasticloadbalancing:DescribeLoadBalancers", "elasticloadbalancing:DescribeTags"}, Source: "internal/service/elbv2/load_balancer_data_source.go (aws_alb is the same data source)"},
	"aws_db_instance":                      {Actions: []string{"rds:DescribeDBInstances"}, Source: "internal/service/rds/instance_data_source.go"},
	"aws_ec2_managed_prefix_list":          {Actions: []string{"ec2:DescribeManagedPrefixLists", "ec2:GetManagedPrefixListEntries"}, Source: "internal/service/ec2/vpc_managed_prefix_list_data_source.go"},
	"aws_cloudfront_cache_policy":          {Actions: []string{"cloudfront:GetCachePolicy", "cloudfront:ListCachePolicies"}, Source: "internal/service/cloudfront/cache_policy_data_source.go"},
	"aws_cloudfront_origin_request_policy": {Actions: []string{"cloudfront:GetOriginRequestPolicy", "cloudfront:ListOriginRequestPolicies"}, Source: "internal/service/cloudfront/origin_request_policy_data_source.go"},
	"aws_elb_service_account":              {Actions: nil, Source: "internal/service/elb/service_account_data_source.go (static map, no API call)"},
	"aws_internet_gateway":                 {Actions: []string{"ec2:DescribeInternetGateways"}, Source: "internal/service/ec2/vpc_internet_gateway_data_source.go"},
	"aws_route_table":                      {Actions: []string{"ec2:DescribeNetworkInterfaces", "ec2:DescribeRouteTables"}, Source: "internal/service/ec2/vpc_route_table_data_source.go"},
	"aws_instance":                         {Actions: []string{"ec2:DescribeInstanceAttribute", "ec2:DescribeInstanceCreditSpecifications", "ec2:DescribeInstanceTypes", "ec2:DescribeInstances", "ec2:DescribeVolumes", "ec2:DescribeVpcs", "ec2:GetPasswordData"}, Source: "internal/service/ec2/ec2_instance_data_source.go"},
	"aws_lambda_function":                  {Actions: []string{"lambda:GetFunction", "lambda:GetFunctionCodeSigningConfig", "lambda:GetFunctionConcurrency", "lambda:ListVersionsByFunction"}, Source: "internal/service/lambda/function_data_source.go"},
	"aws_sns_topic":                        {Actions: []string{"sns:ListTagsForResource", "sns:ListTopics"}, Source: "internal/service/sns/topic_data_source.go"},
	"aws_sqs_queue":                        {Actions: []string{"sqs:GetQueueAttributes", "sqs:GetQueueUrl", "sqs:ListQueueTags"}, Source: "internal/service/sqs/queue_data_source.go"},
}
