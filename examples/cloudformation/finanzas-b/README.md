# FinanzasRosa, model B: S3 + CloudFront + API Gateway + Lambda

Model A with the frontend moved off Amplify: a private S3 bucket behind
CloudFront (origin access control, security headers, a CloudFront Function
that rewrites SPA routes), deployed by CDK's `BucketDeployment`. The API is
identical to model A (HTTP API with a Cognito JWT authorizer, Lambda Node 22
arm64, DynamoDB on-demand, Bedrock).

```
Browser ─▶ CloudFront (+ SPA-rewrite function) ─▶ S3 bucket (private, OAC)
   └─▶ API Gateway HTTP API ─▶ Lambda ─▶ DynamoDB / Bedrock
Cognito user pool
```

```sh
cloudcosttree examples/cloudformation/finanzas-b/cdk.out/FinanzasRosa-arq-b.template.json
cloudcosttree examples/cloudformation/finanzas-b/cdk.out/FinanzasRosa-arq-b.template.json \
  --usage examples/cloudformation/finanzas-b/usage-no-traffic.yaml
```

- CDK adds two Lambdas that run only while CloudFormation deploys the stack
  (`BucketDeployment` and the bucket's auto-delete handler). CloudCostTree
  recognizes them as custom-resource handlers and prices them at $0 a month.
- **No traffic:** $0.23, the S3 bucket's assumed 10 GB (no IaC attribute says
  how much a bucket holds; the report discloses it).
- Billed only by use, so $0 with no traffic: Cognito (10,000 monthly active
  users free; `monthly_active_users`) and the CloudFront Function
  (2,000,000 executions a month free; `monthly_invocations`).
