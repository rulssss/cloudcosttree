# FinanzasRosa, model A: Amplify + API Gateway + Lambda

A small personal-finance web app, written as an AWS CDK app (TypeScript) the
way its team would deploy it (`us-east-1`):

```
Browser ─▶ Amplify Hosting (React SPA, outside the stack: amplify/main.tf)
   │
   └─▶ API Gateway HTTP API (JWT authorizer = Cognito, CORS, 20 rps throttle)
          └─▶ Lambda "api" (Node 22, arm64, 29 s timeout)
                 ├─▶ DynamoDB table (on-demand, PK USER#sub)
                 └─▶ Bedrock (optional AI advisor)
Cognito user pool (Hosted UI, TOTP MFA, PKCE client)
```

The input is the synthesized template, so no AWS account or `cdk synth` is
needed:

```sh
cloudcosttree examples/cloudformation/finanzas-a/cdk.out/FinanzasRosa-arq-a.template.json
cloudcosttree examples/cloudformation/finanzas-a/cdk.out/FinanzasRosa-arq-a.template.json \
  --usage examples/cloudformation/finanzas-a/usage-no-traffic.yaml
cloudcosttree examples/cloudformation/finanzas-a/amplify/main.tf
```

- **Default run:** the usage-billed resources (Lambda, the HTTP API, DynamoDB
  on-demand) are priced from the assumed 1M requests a month, and the report
  says so.
- **`usage-no-traffic.yaml`:** made with
  `cloudcosttree usage init --for <template>`, every value set to 0: the fixed
  cost of this design, $0.00.
- Billed only by use, so $0 with no traffic: the Cognito user pool (10,000
  monthly active users free; declare `monthly_active_users`) and Amplify
  Hosting (declare `monthly_build_minutes`, `monthly_stored_gb`,
  `monthly_served_gb` on `aws_amplify_app.spa` in a usage file for
  `amplify/main.tf`). Bedrock is billed per token and isn't priced.
