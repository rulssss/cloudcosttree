# Serverless API

HTTP API → Lambda (ARM) → DynamoDB on demand. With no traffic it costs close to
nothing.

| | dev | prod |
|---|---|---|
| Requests a month (`usage-*.yaml`) | 100,000 | 10,000,000 |
| Lambda | $0.05 | $8.67 |
| DynamoDB | $0.27 | $7.25 |
| HTTP API | $0.10 | $10.00 |
| Logs | $0.05 | $5.00 |
| **Total a month** | **$0.48** | **$30.92** |

Not in the total: prod's DynamoDB continuous backups, billed per GB stored.

## Why an HTTP API

A Lambda Function URL costs nothing per request ($10.00 a month less in prod),
and it's a good choice for a webhook or an internal tool. The template keeps the
HTTP API for its request limit, which also caps the bill, and for the authorizer
and domain you'll probably add.

## Before real data

The routes have no authorizer: anyone with the URL can call them. Add one.
