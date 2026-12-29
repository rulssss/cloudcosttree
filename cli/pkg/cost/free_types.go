package cost

// freeResourceTypes are resource types AWS does not charge for on their own:
// configuration, wiring and permissions whose cost (if any) is billed on a
// different resource. A type that AWS bills (even only by usage) must NOT be
// here. Any type with no rate still shows as "(free)"; an unlisted one is
// also written to the development log (devlog.go), so the gaps can be
// reviewed. Keys are the internal lowercase
// types: Terraform's resource type without "aws_", and CloudFormation's
// "AWS::Service::Type" lowercased as "service_type".
//
// Where the cost lives instead, per group:
var freeResourceTypes = map[string]bool{
	// IAM has no charge (aws.amazon.com/iam: "offered at no additional charge").
	"iam_role": true, "iam_policy": true, "iam_managedpolicy": true, "iam_role_policy": true,
	"iam_role_policy_attachment": true, "iam_policy_attachment": true, "iam_instance_profile": true,
	"iam_instanceprofile": true, "iam_user": true, "iam_group": true, "iam_user_policy": true,
	"iam_group_policy": true, "iam_openid_connect_provider": true, "iam_service_linked_role": true,

	// VPC building blocks: no hourly charge of their own (NAT gateways,
	// endpoints, IPv4 addresses and data transfer are billed on their own
	// resources).
	"vpc": true, "default_vpc": true, "subnet": true, "ec2_subnet": true, "default_subnet": true,
	"route_table": true, "ec2_routetable": true, "default_route_table": true, "route": true, "ec2_route": true,
	"route_table_association": true, "ec2_subnetroutetableassociation": true, "main_route_table_association": true,
	"internet_gateway": true, "ec2_internetgateway": true, "ec2_vpcgatewayattachment": true,
	"egress_only_internet_gateway": true, "vpc_dhcp_options": true, "vpc_dhcp_options_association": true,
	"network_acl": true, "network_acl_rule": true, "default_network_acl": true,
	"security_group": true, "ec2_securitygroup": true, "default_security_group": true,
	"security_group_rule": true, "ec2_securitygroupingress": true, "ec2_securitygroupegress": true,
	"vpc_security_group_ingress_rule": true, "vpc_security_group_egress_rule": true,
	"vpc_endpoint_route_table_association": true,

	// EC2 / Auto Scaling configuration (instances are billed).
	"launch_template": true, "ec2_launchtemplate": true, "key_pair": true, "placement_group": true,
	"autoscaling_policy": true, "autoscaling_schedule": true,

	// Database/cache subnet and parameter groups (instances/clusters are billed).
	"db_subnet_group": true, "rds_dbsubnetgroup": true, "db_parameter_group": true,
	"rds_cluster_parameter_group": true, "db_option_group": true,
	"elasticache_subnet_group": true, "elasticache_subnetgroup": true, "elasticache_parameter_group": true,
	"redshift_subnet_group": true, "redshift_parameter_group": true, "docdb_subnet_group": true,
	"neptune_subnet_group": true, "dax_subnet_group": true,

	// Load balancer listeners/rules/target groups (the load balancer is billed).
	"lb_listener": true, "lb_listener_rule": true, "lb_target_group": true, "lb_target_group_attachment": true,
	"alb_listener": true, "alb_target_group": true,
	"elasticloadbalancingv2_listener": true, "elasticloadbalancingv2_listenerrule": true,
	"elasticloadbalancingv2_targetgroup": true,

	// Lambda wiring (invocations are billed on the function).
	"lambda_permission": true, "lambda_alias": true, "lambda_layer_version": true, "lambda_layerversion": true,
	"lambda_version": true, "lambda_eventinvokeconfig": true, "lambda_function_event_invoke_config": true,

	// S3 bucket configuration (storage and requests are billed on the bucket).
	"s3_bucket_policy": true, "s3_bucketpolicy": true, "s3_bucket_versioning": true,
	"s3_bucket_public_access_block": true, "s3_bucket_ownership_controls": true,
	"s3_bucket_server_side_encryption_configuration": true, "s3_bucket_acl": true,
	"s3_bucket_cors_configuration": true, "s3_bucket_website_configuration": true,

	// CloudFront configuration (requests and data out are billed on the distribution).
	"cloudfront_origin_access_control": true, "cloudfront_originaccesscontrol": true,
	"cloudfront_origin_access_identity": true, "cloudfront_cache_policy": true,
	"cloudfront_origin_request_policy": true, "cloudfront_response_headers_policy": true,

	// REST API deployment (requests and the cache are billed on the API and
	// its stage).
	"apigateway_deployment": true, "api_gateway_deployment": true,

	// API Gateway HTTP API wiring (requests are billed on the API). VPC links
	// for HTTP APIs carry no charge.
	"apigatewayv2_route": true, "apigatewayv2_stage": true, "apigatewayv2_integration": true,
	"apigatewayv2_authorizer": true, "apigatewayv2_deployment": true, "apigatewayv2_api_mapping": true,
	"apigatewayv2_apimapping": true, "apigatewayv2_vpc_link": true, "apigatewayv2_vpclink": true,

	// ECS control plane (Fargate tasks / EC2 instances are billed).
	"ecs_cluster": true, "ecs_task_definition": true, "ecs_task_definition_referenced": true,
	"ecs_cluster_capacity_providers": true,

	// Cognito clients and hosted-UI domain prefix (the user pool is billed by
	// monthly active users).
	"cognito_user_pool_client": true, "cognito_userpoolclient": true,
	"cognito_user_pool_domain": true, "cognito_userpooldomain": true, "cognito_user_group": true,

	// Amplify branch (builds, storage and data served are billed on the app).
	"amplify_branch": true,

	// Policies and aliases attached to billed resources.
	"sqs_queue_policy": true, "sqs_queuepolicy": true, "sns_topic_policy": true, "sns_topicpolicy": true,
	"kms_alias": true, "cloudwatch_log_resource_policy": true, "ecr_lifecycle_policy": true,
	"ecr_repository_policy": true, "secretsmanager_secret_policy": true,
	"secretsmanager_secrettargetattachment": true, "secretsmanager_secret_version": true,

	// SageMaker model and endpoint configuration (the endpoint instances are billed).
	"sagemaker_model": true, "sagemaker_endpoint_configuration": true,

	// Billed on a sibling resource: Transit Gateway per attachment, VPN per
	// connection, CloudHSM per HSM, Verified Access per endpoint, VPC Lattice
	// per service, Shield Advanced per subscription.
	"ec2_transit_gateway": true, "customer_gateway": true, "cloudhsm_v2_cluster": true,
	"verifiedaccess_group": true, "verifiedaccess_instance": true, "verifiedaccess_trust_provider": true,
	"vpclattice_service_network": true, "vpclattice_service_network_service_association": true,
	"shield_protection": true,

	// A Cloud Map HTTP namespace creates no hosted zone (Cloud Map bills
	// registered instances and API calls, see billedByUsageNotPriced).
	"servicediscovery_httpnamespace": true, "service_discovery_http_namespace": true,

	// A public ACM certificate is free; an exportable one is priced before
	// this point (per domain). Certificates issued by AWS Private CA are
	// billed by that CA, which this type does not model.
	"acm_certificate": true,

	// Priced $0 here by design: GuardDuty protection plans bill by usage,
	// and that cost is reported by the FinOps finding
	// ruleGuardDutyProtectionPlanUncosted instead of a guessed number.
	"guardduty_detector_feature": true,

	// Attaching a WAFv2 web ACL to a resource has no charge of its own: AWS
	// WAF bills per web ACL, rule and request (waf_web_acl). An association
	// to an Amplify app adds Amplify's firewall fee, priced on the
	// amplify_app (AmplifyWAF). Terraform, then CloudFormation/Pulumi names.
	"wafv2_web_acl_association": true, "wafv2_webaclassociation": true,

	// CloudFormation/CDK bookkeeping.
	"cdk_metadata": true, "cloudformation_waitconditionhandle": true,
}

// billedByUsageNotPriced are types AWS bills (often only by usage) that this
// tool has no rate model for yet; the value says what drives the bill, for
// the development log (devlog.go).
var billedByUsageNotPriced = map[string]string{
	"cognito_user_pool":                   "monthly active users",
	"cognito_userpool":                    "monthly active users",
	"cloudfront_function":                 "function invocations",
	"amplify_app":                         "build minutes, stored GB, GB served, SSR requests and compute GB-hours",
	"servicediscovery_service":            "registered instances: $0.10 per instance per month",
	"service_discovery_service":           "registered instances: $0.10 per instance per month",
	"ebs_snapshot":                        "stored snapshot GB per month",
	"ec2_snapshot":                        "stored snapshot GB per month",
	"neptune_cluster":                     "cluster storage GB per month and I/O requests",
	"redshiftserverless_namespace":        "managed storage GB per month",
	"redshiftserverless_workgroup":        "RPU-hours used",
	"ecr_public_repository":               "stored GB",
	"scheduler_schedule":                  "invocations beyond 14 million a month",
	"s3_bucket_replication":               "replicated GB (inter-region transfer, and a per-GB fee with Replication Time Control)",
	"s3_bucket_replication_configuration": "replicated GB (inter-region transfer, and a per-GB fee with Replication Time Control)",
}

// IsFreeResourceType reports whether t (a lowercase internal type) is known
// to carry no AWS charge of its own.
func IsFreeResourceType(t string) bool { return freeResourceTypes[t] }
