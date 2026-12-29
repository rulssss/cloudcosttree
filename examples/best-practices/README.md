# Best-practice templates

Three Terraform starting points with the cost decisions already made, each one
explained in a comment beside it. Copy the folder and change what you need.

| Template | What it is | dev | prod |
|---|---|---|---|
| [`serverless-api`](serverless-api) | HTTP API, a Lambda function on ARM, DynamoDB on demand | $0.48 | $30.92 |
| [`web-app`](web-app) | Load balancer, ECS Fargate on ARM, PostgreSQL on Graviton | $32.90 on its schedule, $49.40 always on | $182.94 |
| [`static-site`](static-site) | A private S3 bucket behind CloudFront | $0.11 | $17.11 |

Per month, in us-east-1, at list price before the free tier, with the volumes in
each template's `usage-dev.yaml` and `usage-prod.yaml` and the price catalog of
2026-12-23. Each README says what the figure leaves out.

```sh
cp -R examples/best-practices/web-app my-app && cd my-app

cloudcosttree . --usage usage-dev.yaml
TF_VAR_environment=prod cloudcosttree . --usage usage-prod.yaml

# Any plan: fail if it goes over an amount
TF_VAR_environment=prod cloudcosttree . --usage usage-prod.yaml --max-monthly-cost 300

# CloudCostTree Roots: check the template's policies too
TF_VAR_environment=prod cloudcosttree . --usage usage-prod.yaml --policies policies.yaml
```

Before you apply one:

- **They were validated and planned, never deployed.** Try it first in an
  account that isn't production.
- Set `name`, `owner` and `region`. `environment` is `dev` or `prod`.
- Set `budget_email` to get an email when the month is forecast to pass the
  budget. It's an alert: it stops nothing. It needs `Project` to be active as a
  cost allocation tag (Billing console).
- Add a remote backend for the state, with a separate state per environment.

A test runs CloudCostTree on every template: the only savings it may find are
the ones each README explains.
