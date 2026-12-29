# Static site

A private S3 bucket behind CloudFront. Only CloudFront can read it.

| | dev | prod |
|---|---|---|
| GB served a month (`usage-*.yaml`) | 1 | 200 |
| CloudFront | $0.09 | $17.00 |
| S3 | $0.02 | $0.11 |
| **Total a month** | **$0.11** | **$17.11** |

Not in the total: requests, the old file versions, and CloudFront's free tier,
which can cover all of this traffic.

To publish, with the bucket name from `terraform output`:

```sh
aws s3 sync ./public "s3://$(terraform output -raw bucket)" --delete
```

`--delete` removes what is no longer in `./public`. The bucket keeps the old
versions for 7 days in dev and 30 in prod, then deletes them.
