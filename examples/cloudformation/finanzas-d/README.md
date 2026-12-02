# FinanzasRosa, model D: CloudFront + API Gateway + VPC Link + ECS Fargate

Model B's frontend, with the API handler moved from Lambda into a container:

```
Browser ─▶ CloudFront ─▶ S3 (private, OAC)
   └─▶ API Gateway HTTP API (JWT, throttling, CORS)
          └─▶ VPC Link ─▶ Cloud Map (SRV) ─▶ ECS Fargate task
                                              0.25 vCPU / 512 MB, x86_64, port 8080
New VPC: 2 AZs, isolated private subnets, no NAT gateway
VPC endpoints: DynamoDB + S3 (gateway, free); ECR api, ECR dkr, Logs, Bedrock (interface)
```

```sh
cloudcosttree examples/cloudformation/finanzas-d/cdk.out/FinanzasRosa-arq-d.template.json
cloudcosttree analyze examples/cloudformation/finanzas-d/cdk.out/FinanzasRosa-arq-d.template.json \
  --usage examples/cloudformation/finanzas-d/usage-no-traffic.yaml
```

With no traffic this design costs **$69.24/month (≈ $0.095/hour)**, and
almost all of it is fixed:

| Line | Monthly |
|---|---|
| 4 interface VPC endpoints × 2 AZs ($0.01 per endpoint-AZ-hour) | $58.40 |
| Fargate task, 0.25 vCPU / 0.5 GB, 24/7 | $9.01 |
| ECR repository, assumed 10 GB of images | $1.00 |
| Route 53 private hosted zone created by the Cloud Map namespace | $0.50 |
| Cloud Map: 1 registered instance (the Fargate task), $0.10 each | $0.10 |
| S3 bucket, assumed 10 GB | $0.23 |

Every rate above matches the AWS Price List for `us-east-1`. With no
traffic, Cognito (monthly active users, 10,000 free) and the CloudFront
Function (2,000,000 executions free) cost $0; declare `monthly_active_users`
and `monthly_invocations` in the usage file to price real traffic.
